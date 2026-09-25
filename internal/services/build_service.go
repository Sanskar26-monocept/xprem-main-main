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
// order, leaving directories implied by the paths.
func (s *BuildService) GetBuildContents(ctx context.Context, appId string, buildId int64) ([]types.BuildEntry, error) {
	build, err := s.GetBuild(ctx, appId, buildId)
	if err != nil {
		return nil, err
	}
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
