package services

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"xprem/config"
	"xprem/internal/bucket"
	"xprem/internal/jobs"
	"xprem/internal/store"
	"xprem/internal/types"
	"xprem/internal/validation"

	"github.com/riverqueue/river"
)

// BuildJobRepository persists server-side build requests.
type BuildJobRepository interface {
	InsertBuildJob(ctx context.Context, job *types.BuildJob) error
	GetBuildJobs(ctx context.Context, appId string, limit int32) ([]types.BuildJob, error)
	GetBuildJob(ctx context.Context, appId string, jobId int64) (*types.BuildJob, error)
	// GetBuildJobForRun also returns the archive hash and the environment.
	GetBuildJobForRun(ctx context.Context, jobId int64) (*types.BuildJob, error)
	// StartBuildJob moves a queued job to running; false when it is no longer queued.
	StartBuildJob(ctx context.Context, jobId int64) (bool, error)
	// AppendBuildJobLog appends output and reports whether a cancel was requested.
	AppendBuildJobLog(ctx context.Context, jobId int64, chunk string, maxLogSize int) (cancelRequested bool, err error)
	GetBuildJobLog(ctx context.Context, appId string, jobId int64, fromChar int) (*types.BuildJobLog, error)
	// FinishBuildJob records the outcome of a job that is still queued or running.
	FinishBuildJob(ctx context.Context, jobId int64, status types.BuildJobStatus, errorMessage string, buildId *int64) error
	// RequestBuildJobCancel reports whether the job was still cancellable.
	RequestBuildJobCancel(ctx context.Context, appId string, jobId int64) (bool, error)
	FailStaleBuildJobs(ctx context.Context, staleFor time.Duration) ([]types.BuildJob, error)
	ClearBuildJobSource(ctx context.Context, appId string, jobId int64) error
	CountBuildJobsUsingSource(ctx context.Context, appId, sourceHash string, exceptJobId int64) (int64, error)
}

// BuildJobQueue is what the service needs of the job system.
type BuildJobQueue interface {
	Enqueue(ctx context.Context, args river.JobArgs) (string, error)
}

const (
	defaultMaxSourceSizeMB = 256
	defaultBuildTimeoutMin = 30
	defaultBuildConcurrent = 1
	// maxBuildLogSize bounds the stored output of one job, in characters.
	maxBuildLogSize = 4 << 20
	// maxBuildConfigHeader bounds the base64 build configuration header; it has
	// to fit the header limits of the proxies in front of the server.
	maxBuildConfigHeader = 7000
	maxBuildEnvVars      = 64
	maxBuildEnvValueLen  = 4096
	buildJobListLimit    = 100
	// buildJobStaleAfter is how long a running job may go without a heartbeat
	// before its server is presumed dead.
	buildJobStaleAfter = 3 * time.Minute
	// BuildJobReapInterval is how often stale jobs are looked for.
	BuildJobReapInterval = time.Minute
)

// ErrBuildServerDisabled is returned when the server was not set up to build.
var ErrBuildServerDisabled = errors.New("server-side builds are not enabled on this server (BUILD_SERVER_ENABLED)")

// ErrBuildSourceTooLarge is returned when the uploaded project exceeds BUILD_MAX_SOURCE_MB.
var ErrBuildSourceTooLarge = errors.New("project archive exceeds the maximum size")

var (
	buildEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	// A Gradle task of the app module that produces an APK: assembleRelease,
	// assemblePreviewRelease, assembleStagingDebug, ...
	gradleTaskPattern = regexp.MustCompile(`^assemble[A-Z][A-Za-z0-9]{0,63}$`)
	// Variables the server owns: letting a profile set them would let it
	// redirect the toolchain or reach the server's own files.
	reservedBuildEnv = map[string]bool{
		"PATH": true, "HOME": true, "USERPROFILE": true, "SHELL": true, "TMPDIR": true, "TEMP": true, "TMP": true,
		"JAVA_HOME": true, "ANDROID_HOME": true, "ANDROID_SDK_ROOT": true, "ANDROID_NDK_HOME": true,
		"GRADLE_USER_HOME": true, "GRADLE_OPTS": true, "JAVA_TOOL_OPTIONS": true, "_JAVA_OPTIONS": true,
		"NODE_OPTIONS": true, "NODE_PATH": true, "LD_PRELOAD": true, "LD_LIBRARY_PATH": true,
		"DYLD_INSERT_LIBRARIES": true, "CI": true, "RELEASE_CHANNEL": true,
	}
)

// BuildServerEnabled reports whether this server builds projects, from
// BUILD_SERVER_ENABLED. It is off by default: a build runs the project's own
// install scripts and Gradle plugins on the server.
func BuildServerEnabled() bool {
	enabled, _ := strconv.ParseBool(config.GetEnv("BUILD_SERVER_ENABLED"))
	return enabled
}

// BuildConcurrency is how many builds run at once on this server.
func BuildConcurrency() int {
	n, err := strconv.Atoi(config.GetEnv("BUILD_CONCURRENCY"))
	if err != nil || n <= 0 {
		return defaultBuildConcurrent
	}
	return n
}

// BuildTimeout bounds one build, from BUILD_TIMEOUT_MINUTES.
func BuildTimeout() time.Duration {
	minutes, err := strconv.Atoi(config.GetEnv("BUILD_TIMEOUT_MINUTES"))
	if err != nil || minutes <= 0 {
		minutes = defaultBuildTimeoutMin
	}
	return time.Duration(minutes) * time.Minute
}

// MaxBuildSourceSize is the cap of the uploaded project archive in bytes.
func MaxBuildSourceSize() int64 {
	megabytes, err := strconv.ParseInt(config.GetEnv("BUILD_MAX_SOURCE_MB"), 10, 64)
	if err != nil || megabytes <= 0 {
		megabytes = defaultMaxSourceSizeMB
	}
	return megabytes << 20
}

func buildWorkRoot() string {
	if dir := config.GetEnv("BUILD_WORK_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), "xprem-builds")
}

// buildCacheDir keeps the Gradle and npm caches between builds.
func buildCacheDir() string {
	if dir := config.GetEnv("BUILD_CACHE_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(buildWorkRoot(), "cache")
}

type BuildJobService struct {
	repo         BuildJobRepository
	bucket       bucket.Bucket
	buildService *BuildService
	queue        BuildJobQueue
}

func NewBuildJobService(repo BuildJobRepository, resolvedBucket bucket.Bucket, buildService *BuildService, queue BuildJobQueue) *BuildJobService {
	return &BuildJobService{repo: repo, bucket: resolvedBucket, buildService: buildService, queue: queue}
}

func (s *BuildJobService) enabled() error {
	if s.repo == nil {
		return store.ErrNotSupportedInStatelessMode
	}
	return nil
}

// BuildJobConfig is what the CLI sends next to the project archive, as a
// base64url JSON header: the resolved eas.json profile and what it knows of
// the project's git state.
type BuildJobConfig struct {
	Profile       string            `json:"profile"`
	GradleCommand string            `json:"gradleCommand"`
	Env           map[string]string `json:"env"`
	types.BuildJobDetails
}

// ParseBuildJobConfig decodes and validates the configuration header.
func ParseBuildJobConfig(header string) (BuildJobConfig, error) {
	var cfg BuildJobConfig
	if header == "" {
		return cfg, validation.Errorf("X-Build-Config", "is required")
	}
	if len(header) > maxBuildConfigHeader {
		return cfg, validation.Errorf("X-Build-Config", "is larger than %d bytes: keep the profile's env small", maxBuildConfigHeader)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(header, "="))
	if err != nil {
		return cfg, validation.Errorf("X-Build-Config", "is not base64url")
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, validation.Errorf("X-Build-Config", "is not valid JSON")
	}
	if cfg.Profile == "" {
		cfg.Profile = "production"
	}
	if err := validation.Name("profile", cfg.Profile); err != nil {
		return cfg, err
	}
	if cfg.GradleCommand == "" {
		cfg.GradleCommand = "assembleRelease"
	}
	if !gradleTaskPattern.MatchString(cfg.GradleCommand) {
		return cfg, validation.Errorf("gradleCommand", "must be an assemble task such as assembleRelease")
	}
	if len(cfg.Env) > maxBuildEnvVars {
		return cfg, validation.Errorf("env", "has more than %d variables", maxBuildEnvVars)
	}
	for key, value := range cfg.Env {
		if !buildEnvKeyPattern.MatchString(key) {
			return cfg, validation.Errorf("env", "%q is not a valid variable name", key)
		}
		if reservedBuildEnv[strings.ToUpper(key)] {
			return cfg, validation.Errorf("env", "%s is managed by the server and cannot be set by a profile", key)
		}
		if len(value) > maxBuildEnvValueLen || strings.ContainsRune(value, 0) || !utf8.ValidString(value) {
			return cfg, validation.Errorf("env", "the value of %s is invalid", key)
		}
	}
	for field, value := range map[string]string{
		"commitHash": cfg.CommitHash, "gitBranch": cfg.GitBranch, "cliVersion": cfg.CliVersion,
	} {
		if err := optionalLabel(field, value); err != nil {
			return cfg, err
		}
	}
	cfg.Message = truncateUTF8(strings.TrimSpace(strings.SplitN(cfg.Message, "\n", 2)[0]), 255)
	if err := optionalLabel("message", cfg.Message); err != nil {
		return cfg, err
	}
	return cfg, nil
}

type CreateBuildJobParams struct {
	AppId       string
	Channel     string
	Config      BuildJobConfig
	RequestedBy string
}

// CreateBuildJob stores the uploaded project archive and queues a build of it.
func (s *BuildJobService) CreateBuildJob(ctx context.Context, params CreateBuildJobParams, body io.Reader) (*types.BuildJob, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	if !BuildServerEnabled() || s.queue == nil {
		return nil, ErrBuildServerDisabled
	}
	if err := validation.Name("channel", params.Channel); err != nil {
		return nil, err
	}

	spool, err := os.CreateTemp("", "xprem-source-*.tgz")
	if err != nil {
		return nil, fmt.Errorf("failed to create a temporary file for the project: %w", err)
	}
	defer func() {
		spool.Close()
		os.Remove(spool.Name())
	}()
	maxSize := MaxBuildSourceSize()
	digest := sha256.New()
	size, err := io.Copy(io.MultiWriter(spool, digest), io.LimitReader(body, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to receive the project: %w", err)
	}
	if size > maxSize {
		return nil, ErrBuildSourceTooLarge
	}
	if size == 0 {
		return nil, validation.Errorf("file", "the uploaded project archive is empty")
	}
	hash := base64.RawURLEncoding.EncodeToString(digest.Sum(nil))
	exists, err := s.bucket.BlobExists(ctx, params.AppId, hash)
	if err != nil {
		return nil, fmt.Errorf("failed to check the storage: %w", err)
	}
	if !exists {
		if _, err := spool.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if err := s.bucket.PutBlob(ctx, params.AppId, hash, spool); err != nil {
			return nil, fmt.Errorf("failed to store the project: %w", err)
		}
	}

	job := &types.BuildJob{
		AppId:         params.AppId,
		Platform:      types.PlatformAndroid,
		Channel:       params.Channel,
		Profile:       params.Config.Profile,
		Status:        types.BuildJobQueued,
		SourceHash:    hash,
		SourceSize:    size,
		Env:           params.Config.Env,
		GradleCommand: params.Config.GradleCommand,
		Details:       params.Config.BuildJobDetails,
		RequestedBy:   params.RequestedBy,
	}
	if err := s.repo.InsertBuildJob(ctx, job); err != nil {
		s.releaseSource(ctx, params.AppId, hash, 0)
		return nil, err
	}
	if _, err := s.queue.Enqueue(ctx, buildJobArgs{JobId: job.Id, AppId: job.AppId}); err != nil {
		s.finish(job.Id, types.BuildJobFailed, "Could not queue the build: "+err.Error(), nil)
		s.releaseSource(ctx, params.AppId, hash, job.Id)
		return nil, err
	}
	log.Printf("🏗️  [BUILD] Queued server build %d of app %s (profile %s, channel %s)", job.Id, job.AppId, job.Profile, job.Channel)
	return job, nil
}

func (s *BuildJobService) ListBuildJobs(ctx context.Context, appId string) ([]types.BuildJob, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	return s.repo.GetBuildJobs(ctx, appId, buildJobListLimit)
}

func (s *BuildJobService) GetBuildJob(ctx context.Context, appId string, jobId int64) (*types.BuildJob, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	return s.repo.GetBuildJob(ctx, appId, jobId)
}

// GetBuildJobLog returns the output from character offset from.
func (s *BuildJobService) GetBuildJobLog(ctx context.Context, appId string, jobId int64, from int) (*types.BuildJobLog, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	if from < 0 {
		from = 0
	}
	return s.repo.GetBuildJobLog(ctx, appId, jobId, from)
}

// CancelBuildJob stops a queued job at once and flags a running one, which
// stops within a second or two.
func (s *BuildJobService) CancelBuildJob(ctx context.Context, appId string, jobId int64) (*types.BuildJob, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	// The job is read first so an unknown id is answered as such.
	before, err := s.repo.GetBuildJob(ctx, appId, jobId)
	if err != nil {
		return nil, err
	}
	changed, err := s.repo.RequestBuildJobCancel(ctx, appId, jobId)
	if err != nil {
		return nil, err
	}
	job, err := s.repo.GetBuildJob(ctx, appId, jobId)
	if err != nil {
		return nil, err
	}
	if changed && before.Status == types.BuildJobQueued && job.Status == types.BuildJobCanceled {
		if forRun, err := s.repo.GetBuildJobForRun(ctx, jobId); err == nil {
			s.releaseSource(ctx, appId, forRun.SourceHash, jobId)
		}
	}
	return job, nil
}

// finish records an outcome with its own context: the job's may be cancelled.
func (s *BuildJobService) finish(jobId int64, status types.BuildJobStatus, message string, buildId *int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.repo.FinishBuildJob(ctx, jobId, status, message, buildId); err != nil {
		log.Printf("⚠️  [BUILD] Could not record the outcome of server build %d: %v", jobId, err)
	}
}

// releaseSource deletes the archive of a finished job unless another job
// still needs the same bytes.
func (s *BuildJobService) releaseSource(ctx context.Context, appId, hash string, jobId int64) {
	if hash == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if jobId != 0 {
		_ = s.repo.ClearBuildJobSource(ctx, appId, jobId)
	}
	others, err := s.repo.CountBuildJobsUsingSource(ctx, appId, hash, jobId)
	if err != nil || others > 0 {
		return
	}
	if deleter, ok := s.bucket.(bucket.BlobDeleter); ok {
		if err := deleter.DeleteBlob(ctx, appId, hash); err != nil {
			log.Printf("⚠️  [BUILD] Could not delete the project archive of app %s: %v", appId, err)
		}
	}
}

// ReapStaleBuildJobs fails the running jobs whose server stopped refreshing
// them and frees their archives.
func (s *BuildJobService) ReapStaleBuildJobs(ctx context.Context) {
	stale, err := s.repo.FailStaleBuildJobs(ctx, buildJobStaleAfter)
	if err != nil {
		log.Printf("⚠️  [BUILD] Sweep of stale server builds failed: %v", err)
		return
	}
	for _, job := range stale {
		s.releaseSource(ctx, job.AppId, job.SourceHash, job.Id)
		log.Printf("⚠️  [BUILD] Server build %d of app %s lost its worker and was marked failed", job.Id, job.AppId)
	}
}

// RunBuildJobReaper looks for stale jobs every BuildJobReapInterval until ctx ends.
func (s *BuildJobService) RunBuildJobReaper(ctx context.Context) {
	if s.enabled() != nil || !BuildServerEnabled() {
		return
	}
	ticker := time.NewTicker(BuildJobReapInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.ReapStaleBuildJobs(ctx)
		}
	}
}

// --- queue worker ---

const buildJobKind = "build-apk"

type buildJobArgs struct {
	JobId int64  `json:"jobId"`
	AppId string `json:"appId"`
}

func (buildJobArgs) Kind() string { return buildJobKind }

func (buildJobArgs) InsertOpts() river.InsertOpts {
	// A build is never retried: it is slow, and its log is the record of what
	// went wrong.
	return river.InsertOpts{Queue: jobs.QueueBuild, MaxAttempts: 1}
}

type buildJobWorker struct {
	river.WorkerDefaults[buildJobArgs]
	service *BuildJobService
}

func (w *buildJobWorker) Timeout(*river.Job[buildJobArgs]) time.Duration {
	return BuildTimeout() + time.Minute
}

func (w *buildJobWorker) Work(ctx context.Context, job *river.Job[buildJobArgs]) error {
	w.service.runBuildJob(ctx, job.Args.JobId)
	return nil
}

func RegisterBuildJobWorker(workers *river.Workers, service *BuildJobService) {
	river.AddWorker(workers, &buildJobWorker{service: service})
}

// buildEnvironment is the whole environment of a build's processes. Nothing of
// the server's own is passed on except the toolchain locations, so a project's
// scripts cannot read the server's database URL or keys.
func buildEnvironment(job *types.BuildJob, home string) []string {
	cache := buildCacheDir()
	env := map[string]string{
		"HOME":                       home,
		"CI":                         "1",
		"RELEASE_CHANNEL":            job.Channel,
		"EXPO_NO_TELEMETRY":          "1",
		"EXPO_NO_GIT_STATUS":         "1",
		"GRADLE_USER_HOME":           filepath.Join(cache, "gradle"),
		"npm_config_cache":           filepath.Join(cache, "npm"),
		"npm_config_update_notifier": "false",
	}
	for _, key := range []string{"PATH", "JAVA_HOME", "ANDROID_HOME", "ANDROID_SDK_ROOT", "LANG", "LC_ALL", "SystemRoot"} {
		if value := os.Getenv(key); value != "" {
			env[key] = value
		}
	}
	for key, value := range job.Env {
		env[key] = value
	}
	out := make([]string, 0, len(env))
	for key, value := range env {
		out = append(out, key+"="+value)
	}
	sort.Strings(out)
	return out
}
