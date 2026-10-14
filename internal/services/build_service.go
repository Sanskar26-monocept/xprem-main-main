package services

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"xprem/config"
	"xprem/internal/bucket"
	"xprem/internal/store"
	"xprem/internal/types"
	"xprem/internal/validation"
)

// BuildRepository persists the uploaded native builds. It only exists on the
// control plane: a stateless server has nowhere to keep the share tokens.
type BuildRepository interface {
	InsertBuild(ctx context.Context, build *types.Build) error
	GetBuilds(ctx context.Context, appId string, limit int32) ([]types.Build, error)
	GetBuild(ctx context.Context, appId string, buildId int64) (*types.Build, error)
	GetBuildByShareToken(ctx context.Context, shareToken string) (*types.Build, error)
	DeleteBuild(ctx context.Context, appId string, buildId int64) error
	SetBuildProjectFiles(ctx context.Context, appId string, buildId int64, files []string) error
	GetBuildProjectFiles(ctx context.Context, appId string, buildId int64) ([]string, error)
}

// BuildPurgeRepository is what the sweeper needs on top of BuildRepository to
// free the files of expired builds. It is separate so a repository that cannot
// purge (the stateless server has none at all) simply never sweeps.
type BuildPurgeRepository interface {
	// GetExpiredBuilds lists builds past their expiry whose stored file has not
	// been removed yet.
	GetExpiredBuilds(ctx context.Context, limit int32) ([]types.ExpiredBuild, error)
	// CountBuildBlobReferences counts what besides exceptBuildId still uses the
	// stored file: builds not purged yet and update assets with the same bytes.
	CountBuildBlobReferences(ctx context.Context, appId, blobHash string, exceptBuildId int64) (int64, error)
	// MarkBuildPurged keeps the row but records the file as gone, with the
	// archive's file listing kept in its place.
	MarkBuildPurged(ctx context.Context, appId string, buildId int64, contents []types.BuildEntry) error
	// GetBuildContentsSnapshot returns the listing kept for a purged build;
	// purged is false while the build's file is still stored.
	GetBuildContentsSnapshot(ctx context.Context, appId string, buildId int64) (entries []types.BuildEntry, purged bool, err error)
}

// buildPurgeBatch is how many expired builds one sweep step handles.
const buildPurgeBatch = 100

// BuildPurgeInterval is how often the sweeper looks for expired builds.
const BuildPurgeInterval = time.Hour

// defaultMaxBuildSizeMB bounds one upload when BUILD_MAX_SIZE_MB is unset.
// Release APKs of React Native apps sit in the 20-150 MB range.
const defaultMaxBuildSizeMB = 512

// defaultBuildRetentionDays is how long a new build's share link works when
// BUILD_RETENTION_DAYS is unset.
const defaultBuildRetentionDays = 15

// buildListLimit caps the dashboard listing; older builds stay installable
// through their links, they just drop off the table.
const buildListLimit = 200

// maxBuildEntries bounds the file listing of one build. A React Native APK
// holds a few thousand entries; the cap only guards against a pathological
// archive.
const maxBuildEntries = 50_000

// maxProjectFiles and maxProjectFilePathLen bound the project listing a CLI
// may attach to a build: generous for an app, small next to the APK itself.
const (
	maxProjectFiles       = 50_000
	maxProjectFilePathLen = 1024
)

// shareTokenBytes is 256 bits of entropy, encoded as 43 base64url characters.
const shareTokenBytes = 32

// ErrBuildTooLarge is returned when an upload exceeds BUILD_MAX_SIZE_MB.
var ErrBuildTooLarge = errors.New("build exceeds the maximum upload size")

type BuildService struct {
	buildRepo BuildRepository
	bucket    bucket.Bucket
}

func NewBuildService(buildRepo BuildRepository, resolvedBucket bucket.Bucket) *BuildService {
	return &BuildService{buildRepo: buildRepo, bucket: resolvedBucket}
}

type UploadBuildParams struct {
	AppId          string
	Platform       types.Platform
	Channel        string
	RuntimeVersion string
	AppVersion     string
	VersionCode    string
	Message        string
	CommitHash     string
	FileName       string
	UploadedBy     string
	Details        types.BuildDetails
}

// MaxBuildSize is the upload cap in bytes, from BUILD_MAX_SIZE_MB.
func MaxBuildSize() int64 {
	megabytes, err := strconv.ParseInt(config.GetEnv("BUILD_MAX_SIZE_MB"), 10, 64)
	if err != nil || megabytes <= 0 {
		megabytes = defaultMaxBuildSizeMB
	}
	return megabytes << 20
}

// BuildRetention is how long after upload a build's share link keeps working,
// from BUILD_RETENTION_DAYS.
func BuildRetention() time.Duration {
	days, err := strconv.Atoi(config.GetEnv("BUILD_RETENTION_DAYS"))
	if err != nil || days <= 0 {
		days = defaultBuildRetentionDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// BuildShareURL is the public install page of a build. It is absolute, since
// it is meant to be pasted into a chat or opened from a phone.
func BuildShareURL(shareToken string) string {
	return publicBaseURL() + "/install/" + shareToken
}

// BuildDownloadURL points straight at the file, for tools (adb, CI) that want
// the APK rather than the page.
func BuildDownloadURL(shareToken string) string {
	return BuildShareURL(shareToken) + "/download"
}

func publicBaseURL() string {
	if baseURL := config.BaseURL(); baseURL != "" {
		return baseURL
	}
	return "http://localhost:3000"
}

func (s *BuildService) enabled() error {
	if s.buildRepo == nil {
		return store.ErrNotSupportedInStatelessMode
	}
	return nil
}

// UploadBuild stores body as a new build of params.AppId and returns it with
// its share token. The body is spooled to a temporary file first: its hash
// names the stored object, so it has to be known before the object is written,
// and the archive has to be opened to check it really is an APK.
func (s *BuildService) UploadBuild(ctx context.Context, params UploadBuildParams, body io.Reader) (*types.Build, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	if err := validateUploadBuildParams(&params); err != nil {
		return nil, err
	}

	spool, err := os.CreateTemp("", "xprem-build-*.apk")
	if err != nil {
		return nil, fmt.Errorf("failed to create a temporary file for the build: %w", err)
	}
	defer func() {
		spool.Close()
		os.Remove(spool.Name())
	}()

	maxSize := MaxBuildSize()
	digest := sha256.New()
	// One byte past the cap is how an oversized body is told apart from one
	// that is exactly at it.
	size, err := io.Copy(io.MultiWriter(spool, digest), io.LimitReader(body, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to receive the build: %w", err)
	}
	if size > maxSize {
		return nil, ErrBuildTooLarge
	}
	if size == 0 {
		return nil, validation.Errorf("file", "the uploaded build is empty")
	}
	if err := ensureIsAPK(spool, size); err != nil {
		return nil, err
	}

	hash := base64.RawURLEncoding.EncodeToString(digest.Sum(nil))
	exists, err := s.bucket.BlobExists(ctx, params.AppId, hash)
	if err != nil {
		return nil, fmt.Errorf("failed to check the build storage: %w", err)
	}
	// Rebuilding identical sources yields identical bytes; the object is
	// already there and only a new row (and link) is needed.
	if !exists {
		if _, err := spool.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if err := s.bucket.PutBlob(ctx, params.AppId, hash, spool); err != nil {
			return nil, fmt.Errorf("failed to store the build: %w", err)
		}
	}

	shareToken, err := newShareToken()
	if err != nil {
		return nil, err
	}
	build := &types.Build{
		AppId:          params.AppId,
		Platform:       params.Platform,
		Channel:        params.Channel,
		RuntimeVersion: params.RuntimeVersion,
		AppVersion:     params.AppVersion,
		VersionCode:    params.VersionCode,
		Message:        params.Message,
		CommitHash:     params.CommitHash,
		FileName:       params.FileName,
		BlobHash:       hash,
		Size:           size,
		ShareToken:     shareToken,
		UploadedBy:     params.UploadedBy,
		ExpiresAt:      time.Now().Add(BuildRetention()),
		BuildDetails:   params.Details,
	}
	if err := s.buildRepo.InsertBuild(ctx, build); err != nil {
		return nil, err
	}
	return build, nil
}

func (s *BuildService) ListBuilds(ctx context.Context, appId string) ([]types.Build, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	return s.buildRepo.GetBuilds(ctx, appId, buildListLimit)
}

// GetBuild returns one build of appId.
func (s *BuildService) GetBuild(ctx context.Context, appId string, buildId int64) (*types.Build, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	return s.buildRepo.GetBuild(ctx, appId, buildId)
}

// GetBuildContents lists the files inside a build's archive, in archive
// order, leaving directories implied by the paths. Once the archive has been
// removed (the build expired and was purged) the listing kept at that moment
// is returned, so the build reads the same as before.
func (s *BuildService) GetBuildContents(ctx context.Context, appId string, buildId int64) ([]types.BuildEntry, error) {
	build, err := s.GetBuild(ctx, appId, buildId)
	if err != nil {
		return nil, err
	}
	if repo, ok := s.buildRepo.(BuildPurgeRepository); ok {
		entries, purged, err := repo.GetBuildContentsSnapshot(ctx, appId, buildId)
		if err != nil {
			return nil, err
		}
		if purged {
			return entries, nil
		}
	}
	return s.readArchiveEntries(ctx, build)
}

// readArchiveEntries lists the files of the stored archive of build.
func (s *BuildService) readArchiveEntries(ctx context.Context, build *types.Build) ([]types.BuildEntry, error) {
	file, err := s.OpenBuildFile(ctx, build)
	if err != nil {
		return nil, err
	}
	defer file.Reader.Close()

	// A zip is read from its end, so it needs random access: the local
	// bucket hands back a file that has it; other storage is spooled first.
	readerAt, ok := file.Reader.(io.ReaderAt)
	if !ok {
		spool, err := os.CreateTemp("", "xprem-build-*.apk")
		if err != nil {
			return nil, fmt.Errorf("failed to create a temporary file for the build: %w", err)
		}
		defer func() {
			spool.Close()
			os.Remove(spool.Name())
		}()
		if _, err := io.Copy(spool, file.Reader); err != nil {
			return nil, fmt.Errorf("failed to read the build: %w", err)
		}
		readerAt = spool
	}
	archive, err := zip.NewReader(readerAt, build.Size)
	if err != nil {
		return nil, fmt.Errorf("failed to open the build archive: %w", err)
	}

	entries := make([]types.BuildEntry, 0, min(len(archive.File), maxBuildEntries))
	for _, entry := range archive.File {
		if strings.HasSuffix(entry.Name, "/") {
			continue
		}
		if len(entries) == maxBuildEntries {
			break
		}
		entries = append(entries, types.BuildEntry{
			Path:           entry.Name,
			Size:           entry.UncompressedSize64,
			CompressedSize: entry.CompressedSize64,
		})
	}
	return entries, nil
}

// SetBuildProjectFiles records the files of the project a build was made
// from, once. The upload route is judged by its channel, so the listing must
// name a build of that same channel; any other is answered as unknown.
func (s *BuildService) SetBuildProjectFiles(ctx context.Context, appId, channel string, buildId int64, files []string) error {
	build, err := s.GetBuild(ctx, appId, buildId)
	if err != nil {
		return err
	}
	if build.Channel != channel {
		return &store.ErrResourceNotFound{Resource: "build", Identifier: strconv.FormatInt(buildId, 10)}
	}
	if len(files) > maxProjectFiles {
		return validation.Errorf("files", "lists %d files, more than the %d a build may record", len(files), maxProjectFiles)
	}
	for _, file := range files {
		if len(file) > maxProjectFilePathLen {
			return validation.Errorf("files", "a path exceeds %d bytes", maxProjectFilePathLen)
		}
		if err := validation.DisplayName("files", file); err != nil {
			return err
		}
	}
	// An empty listing is kept as such, telling "nothing to list" apart from
	// "never sent".
	if files == nil {
		files = []string{}
	}
	return s.buildRepo.SetBuildProjectFiles(ctx, appId, buildId, files)
}

// GetBuildProjectFiles returns a build's project listing, nil when its CLI
// never sent one.
func (s *BuildService) GetBuildProjectFiles(ctx context.Context, appId string, buildId int64) ([]string, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	return s.buildRepo.GetBuildProjectFiles(ctx, appId, buildId)
}

// DeleteBuild removes the build's row, which is what revokes its share link.
// The stored object is left in place: objects are content-addressed and
// shared, so another build (or an update asset) may name the same bytes.
func (s *BuildService) DeleteBuild(ctx context.Context, appId string, buildId int64) error {
	if err := s.enabled(); err != nil {
		return err
	}
	return s.buildRepo.DeleteBuild(ctx, appId, buildId)
}

// GetSharedBuild resolves a share token. A token of the wrong shape is
// answered like an unknown one, without reaching the database.
func (s *BuildService) GetSharedBuild(ctx context.Context, shareToken string) (*types.Build, error) {
	if err := s.enabled(); err != nil {
		return nil, err
	}
	if bucket.ValidateBlobHash(shareToken) != nil {
		return nil, &store.ErrResourceNotFound{Resource: "build", Identifier: "share link"}
	}
	return s.buildRepo.GetBuildByShareToken(ctx, shareToken)
}

// OpenBuildFile returns the stored bytes of build. The caller closes the reader.
func (s *BuildService) OpenBuildFile(ctx context.Context, build *types.Build) (*types.BucketFile, error) {
	file, err := s.bucket.GetBlob(ctx, build.AppId, build.BlobHash)
	if err != nil {
		return nil, fmt.Errorf("failed to read the build: %w", err)
	}
	if file == nil {
		return nil, &store.ErrResourceNotFound{Resource: "build file", Identifier: build.FileName}
	}
	return file, nil
}

func validateUploadBuildParams(params *UploadBuildParams) error {
	if params.Platform != types.PlatformAndroid {
		return validation.Errorf("platform", "only android builds (APK) are supported")
	}
	if err := validation.Name("channel", params.Channel); err != nil {
		return err
	}
	for field, value := range map[string]string{
		"runtimeVersion": params.RuntimeVersion,
		"appVersion":     params.AppVersion,
		"versionCode":    params.VersionCode,
		"commitHash":     params.CommitHash,
		"buildProfile":   params.Details.BuildProfile,
		"gitBranch":      params.Details.GitBranch,
		"sdkVersion":     params.Details.SdkVersion,
		"cliVersion":     params.Details.CliVersion,
		"buildHost":      params.Details.BuildHost,
	} {
		if err := optionalLabel(field, value); err != nil {
			return err
		}
	}
	if duration := params.Details.BuildDurationMs; duration != nil && *duration < 0 {
		return validation.Errorf("buildDurationMs", "must not be negative")
	}
	// A commit message may span lines; the listing only has room for its
	// subject anyway.
	params.Message = truncateUTF8(strings.TrimSpace(strings.SplitN(params.Message, "\n", 2)[0]), 255)
	if err := optionalLabel("message", params.Message); err != nil {
		return err
	}

	params.FileName = path.Base(strings.ReplaceAll(params.FileName, "\\", "/"))
	if params.FileName == "." || params.FileName == "/" || params.FileName == "" {
		params.FileName = "app-release.apk"
	}
	if !strings.HasSuffix(strings.ToLower(params.FileName), ".apk") {
		params.FileName += ".apk"
	}
	return validation.DisplayName("fileName", params.FileName)
}

// truncateUTF8 cuts value to at most maxBytes without splitting a rune: TEXT
// columns refuse invalid UTF-8.
func truncateUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

func optionalLabel(field, value string) error {
	if value == "" {
		return nil
	}
	return validation.DisplayName(field, value)
}

// ensureIsAPK opens the spooled upload as a zip archive and looks for the
// manifest every APK carries, so the share link can never serve something
// that is not an Android package.
func ensureIsAPK(file *os.File, size int64) error {
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return validation.Errorf("file", "the uploaded file is not an APK (not a zip archive)")
	}
	for _, entry := range archive.File {
		if entry.Name == "AndroidManifest.xml" {
			return nil
		}
	}
	return validation.Errorf("file", "the uploaded file is not an APK (no AndroidManifest.xml)")
}

func newShareToken() (string, error) {
	raw := make([]byte, shareTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("failed to generate a share token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// PurgeExpiredBuilds removes the stored file of every build whose retention has
// run out, then marks the build purged. The row stays so the dashboard still
// lists the build, with the archive's file listing and the project listing
// kept so its detail page reads the same as before. The file is only
// deleted when no other build and no update asset still uses the same bytes
// (objects are content-addressed, so a rebuild of identical sources shares
// one). It returns how many builds were purged.
//
// Deleting a missing file succeeds, so a sweep that stopped halfway, or two
// servers sweeping at once, only repeat work.
func (s *BuildService) PurgeExpiredBuilds(ctx context.Context) (int, error) {
	repo, ok := s.buildRepo.(BuildPurgeRepository)
	if !ok {
		return 0, nil
	}
	deleter, ok := s.bucket.(bucket.BlobDeleter)
	if !ok {
		return 0, errors.New("the storage backend cannot delete blobs")
	}

	purged := 0
	for {
		batch, err := repo.GetExpiredBuilds(ctx, buildPurgeBatch)
		if err != nil {
			return purged, err
		}
		failures := 0
		for _, build := range batch {
			if err := s.purgeBuild(ctx, repo, deleter, build); err != nil {
				log.Printf("⚠️  [BUILD] Could not purge build %d of app %s: %v", build.Id, build.AppId, err)
				failures++
				continue
			}
			purged++
		}
		// A failing build stays at the head of the list, so stop rather than
		// ask for the same batch again; the next sweep retries it.
		if failures > 0 || len(batch) < buildPurgeBatch {
			return purged, nil
		}
	}
}

func (s *BuildService) purgeBuild(ctx context.Context, repo BuildPurgeRepository, deleter bucket.BlobDeleter, build types.ExpiredBuild) error {
	// The listing is read while the file is still there.
	contents, err := s.archiveSnapshot(ctx, build)
	if err != nil {
		return err
	}
	references, err := repo.CountBuildBlobReferences(ctx, build.AppId, build.BlobHash, build.Id)
	if err != nil {
		return err
	}
	if references == 0 {
		if err := deleter.DeleteBlob(ctx, build.AppId, build.BlobHash); err != nil {
			return fmt.Errorf("failed to delete the build file: %w", err)
		}
	}
	return repo.MarkBuildPurged(ctx, build.AppId, build.Id, contents)
}

// archiveSnapshot is the file listing to keep for a build about to lose its
// archive; empty when the archive is already gone, which must not hold the
// build back from being marked purged.
func (s *BuildService) archiveSnapshot(ctx context.Context, build types.ExpiredBuild) ([]types.BuildEntry, error) {
	exists, err := s.bucket.BlobExists(ctx, build.AppId, build.BlobHash)
	if err != nil {
		return nil, fmt.Errorf("failed to check the build storage: %w", err)
	}
	if !exists {
		return []types.BuildEntry{}, nil
	}
	return s.readArchiveEntries(ctx, &types.Build{AppId: build.AppId, BlobHash: build.BlobHash, Size: build.Size})
}

// RunBuildPurger sweeps expired builds once shortly after start and then every
// BuildPurgeInterval, until ctx is cancelled.
func (s *BuildService) RunBuildPurger(ctx context.Context) {
	if s.enabled() != nil {
		return
	}
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if purged, err := s.PurgeExpiredBuilds(ctx); err != nil {
			log.Printf("⚠️  [BUILD] Sweep of expired builds failed: %v", err)
		} else if purged > 0 {
			log.Printf("🧹 [BUILD] Removed the files of %d expired build(s)", purged)
		}
		timer.Reset(BuildPurgeInterval)
	}
}
