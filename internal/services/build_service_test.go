package services

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
	"xprem/internal/bucket"
	"xprem/internal/store"
	"xprem/internal/types"
	"xprem/internal/validation"
)

const buildTestAppId = "7f9e3b1c-2d4a-4c8e-9f10-5a6b7c8d9e0f"

type fakeBuildRepo struct {
	builds       []types.Build
	nextId       int64
	projectFiles map[int64][]string
}

func (f *fakeBuildRepo) InsertBuild(_ context.Context, build *types.Build) error {
	f.nextId++
	build.Id = f.nextId
	f.builds = append(f.builds, *build)
	return nil
}

func (f *fakeBuildRepo) GetBuilds(_ context.Context, appId string, _ int32) ([]types.Build, error) {
	var out []types.Build
	for _, build := range f.builds {
		if build.AppId == appId {
			out = append(out, build)
		}
	}
	return out, nil
}

func (f *fakeBuildRepo) GetBuild(_ context.Context, appId string, buildId int64) (*types.Build, error) {
	for _, build := range f.builds {
		if build.AppId == appId && build.Id == buildId {
			found := build
			return &found, nil
		}
	}
	return nil, &store.ErrResourceNotFound{Resource: "build", Identifier: "x"}
}

func (f *fakeBuildRepo) SetBuildProjectFiles(_ context.Context, _ string, buildId int64, files []string) error {
	if _, recorded := f.projectFiles[buildId]; recorded {
		return store.ErrProjectFilesRecorded
	}
	if f.projectFiles == nil {
		f.projectFiles = map[int64][]string{}
	}
	f.projectFiles[buildId] = files
	return nil
}

func (f *fakeBuildRepo) GetBuildProjectFiles(_ context.Context, _ string, buildId int64) ([]string, error) {
	return f.projectFiles[buildId], nil
}

func (f *fakeBuildRepo) GetBuildByShareToken(_ context.Context, shareToken string) (*types.Build, error) {
	for _, build := range f.builds {
		if build.ShareToken == shareToken {
			found := build
			return &found, nil
		}
	}
	return nil, &store.ErrResourceNotFound{Resource: "build", Identifier: "share link"}
}

func (f *fakeBuildRepo) DeleteBuild(_ context.Context, appId string, buildId int64) error {
	for i, build := range f.builds {
		if build.AppId == appId && build.Id == buildId {
			f.builds = append(f.builds[:i], f.builds[i+1:]...)
			return nil
		}
	}
	return &store.ErrResourceNotFound{Resource: "build", Identifier: "x"}
}

func newBuildTestService(t *testing.T) (*BuildService, *fakeBuildRepo) {
	t.Helper()
	t.Setenv("STORAGE_MODE", "local")
	t.Setenv("LOCAL_BUCKET_BASE_PATH", t.TempDir())
	t.Setenv("BASE_URL", "https://ota.example.com/xprem")
	t.Setenv("BUILD_MAX_SIZE_MB", "")
	t.Setenv("BUILD_RETENTION_DAYS", "")
	bucket.ResetBucketInstance()
	t.Cleanup(bucket.ResetBucketInstance)
	repo := &fakeBuildRepo{}
	return NewBuildService(repo, bucket.GetBucket()), repo
}

// fakeAPK is the smallest archive the service accepts: a zip holding an
// AndroidManifest.xml entry.
func fakeAPK(t *testing.T, manifestEntry string) []byte {
	t.Helper()
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, name := range []string{manifestEntry, "classes.dex"} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = entry.Write([]byte("content of " + name))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func androidParams() UploadBuildParams {
	return UploadBuildParams{
		AppId:          buildTestAppId,
		Platform:       types.PlatformAndroid,
		Channel:        "production",
		RuntimeVersion: "1.0.0",
		AppVersion:     "1.2.0",
		VersionCode:    "12",
		Message:        "Fix login\n\nLong body that the listing drops",
		FileName:       "C:\\builds\\app-release.apk",
		UploadedBy:     "ci",
	}
}

func TestUploadBuildStoresTheAPKAndMintsAShareLink(t *testing.T) {
	service, repo := newBuildTestService(t)
	apk := fakeAPK(t, "AndroidManifest.xml")

	build, err := service.UploadBuild(context.Background(), androidParams(), bytes.NewReader(apk))
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}
	if build.Size != int64(len(apk)) {
		t.Errorf("size = %d, want %d", build.Size, len(apk))
	}
	if build.FileName != "app-release.apk" {
		t.Errorf("file name = %q, want the base name only", build.FileName)
	}
	if build.Message != "Fix login" {
		t.Errorf("message = %q, want the subject line only", build.Message)
	}
	if len(build.ShareToken) != 43 {
		t.Errorf("share token %q is not 43 base64url characters", build.ShareToken)
	}
	if got := BuildShareURL(build.ShareToken); got != "https://ota.example.com/xprem/install/"+build.ShareToken {
		t.Errorf("share url = %q", got)
	}
	if len(repo.builds) != 1 {
		t.Fatalf("stored %d rows, want 1", len(repo.builds))
	}

	shared, err := service.GetSharedBuild(context.Background(), build.ShareToken)
	if err != nil {
		t.Fatalf("share token did not resolve: %v", err)
	}
	file, err := service.OpenBuildFile(context.Background(), shared)
	if err != nil {
		t.Fatalf("could not open stored build: %v", err)
	}
	defer file.Reader.Close()
	stored, _ := io.ReadAll(file.Reader)
	if !bytes.Equal(stored, apk) {
		t.Error("stored bytes differ from the uploaded APK")
	}
}

func TestUploadBuildExpiresAfterTheRetentionPeriod(t *testing.T) {
	cases := []struct {
		env  string
		want time.Duration
	}{
		{"", 15 * 24 * time.Hour},
		{"3", 3 * 24 * time.Hour},
		{"not-a-number", 15 * 24 * time.Hour},
	}
	for _, tc := range cases {
		service, _ := newBuildTestService(t)
		t.Setenv("BUILD_RETENTION_DAYS", tc.env)

		before := time.Now()
		build, err := service.UploadBuild(context.Background(), androidParams(), bytes.NewReader(fakeAPK(t, "AndroidManifest.xml")))
		if err != nil {
			t.Fatalf("BUILD_RETENTION_DAYS=%q: upload failed: %v", tc.env, err)
		}
		if build.ExpiresAt.Before(before.Add(tc.want)) || build.ExpiresAt.After(time.Now().Add(tc.want)) {
			t.Errorf("BUILD_RETENTION_DAYS=%q: expires at %v, want %v after upload", tc.env, build.ExpiresAt, tc.want)
		}
		if build.IsExpired(time.Now()) || !build.IsExpired(build.ExpiresAt) {
			t.Errorf("BUILD_RETENTION_DAYS=%q: expiry boundary is wrong", tc.env)
		}
	}
}

func TestUploadBuildKeepsHowItWasBuilt(t *testing.T) {
	service, _ := newBuildTestService(t)
	dirty := true
	duration := int64(1_137_000)
	params := androidParams()
	params.Details = types.BuildDetails{
		BuildProfile:    "release",
		GitBranch:       "feature/login",
		GitDirty:        &dirty,
		SdkVersion:      "57.0.24",
		CliVersion:      "build-apk.js (Node 24.1.0)",
		BuildHost:       "Windows x64",
		BuildDurationMs: &duration,
	}

	build, err := service.UploadBuild(context.Background(), params, bytes.NewReader(fakeAPK(t, "AndroidManifest.xml")))
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}
	stored, err := service.GetBuild(context.Background(), buildTestAppId, build.Id)
	if err != nil {
		t.Fatalf("GetBuild: %v", err)
	}
	if stored.GitBranch != "feature/login" || stored.GitDirty == nil || !*stored.GitDirty ||
		stored.BuildDurationMs == nil || *stored.BuildDurationMs != duration || stored.BuildHost != "Windows x64" {
		t.Errorf("details did not survive the upload: %+v", stored.BuildDetails)
	}

	negative := int64(-1)
	params.Details = types.BuildDetails{BuildDurationMs: &negative}
	_, err = service.UploadBuild(context.Background(), params, bytes.NewReader(fakeAPK(t, "AndroidManifest.xml")))
	var valErr *validation.Error
	if !errors.As(err, &valErr) {
		t.Errorf("negative build duration: err = %v, want a validation error", err)
	}
}

func TestGetBuildContentsListsTheFilesInTheAPK(t *testing.T) {
	service, _ := newBuildTestService(t)
	build, err := service.UploadBuild(context.Background(), androidParams(), bytes.NewReader(fakeAPK(t, "AndroidManifest.xml")))
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}

	entries, err := service.GetBuildContents(context.Background(), buildTestAppId, build.Id)
	if err != nil {
		t.Fatalf("GetBuildContents: %v", err)
	}
	var paths []string
	for _, entry := range entries {
		paths = append(paths, entry.Path)
		if entry.Size == 0 {
			t.Errorf("%s: size 0, want the uncompressed size", entry.Path)
		}
	}
	if strings.Join(paths, ",") != "AndroidManifest.xml,classes.dex" {
		t.Errorf("paths = %v", paths)
	}

	// Another app cannot read the build by guessing its id.
	_, err = service.GetBuildContents(context.Background(), "00000000-0000-0000-0000-000000000000", build.Id)
	var notFound *store.ErrResourceNotFound
	if !errors.As(err, &notFound) {
		t.Errorf("foreign app: err = %v, want not found", err)
	}
}

func TestProjectFilesAreRecordedOncePerBuildOfTheChannel(t *testing.T) {
	service, _ := newBuildTestService(t)
	ctx := context.Background()
	build, err := service.UploadBuild(ctx, androidParams(), bytes.NewReader(fakeAPK(t, "AndroidManifest.xml")))
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}

	if files, _ := service.GetBuildProjectFiles(ctx, buildTestAppId, build.Id); files != nil {
		t.Errorf("before any listing: files = %v, want nil (never sent)", files)
	}

	// The upload route is judged by its channel: another channel's key must
	// not reach this build.
	var notFound *store.ErrResourceNotFound
	err = service.SetBuildProjectFiles(ctx, buildTestAppId, "staging", build.Id, []string{"app.json"})
	if !errors.As(err, &notFound) {
		t.Errorf("other channel: err = %v, want not found", err)
	}

	var valErr *validation.Error
	err = service.SetBuildProjectFiles(ctx, buildTestAppId, "production", build.Id, []string{"ok.js", "bad" + string(rune(0)) + "name"})
	if !errors.As(err, &valErr) {
		t.Errorf("control character in a path: err = %v, want a validation error", err)
	}
	err = service.SetBuildProjectFiles(ctx, buildTestAppId, "production", build.Id, make([]string, maxProjectFiles+1))
	if !errors.As(err, &valErr) {
		t.Errorf("too many files: err = %v, want a validation error", err)
	}

	listing := []string{"app.json", "src/App.tsx"}
	if err := service.SetBuildProjectFiles(ctx, buildTestAppId, "production", build.Id, listing); err != nil {
		t.Fatalf("SetBuildProjectFiles: %v", err)
	}
	files, err := service.GetBuildProjectFiles(ctx, buildTestAppId, build.Id)
	if err != nil || strings.Join(files, ",") != "app.json,src/App.tsx" {
		t.Errorf("files = %v, %v", files, err)
	}
	err = service.SetBuildProjectFiles(ctx, buildTestAppId, "production", build.Id, []string{"other.js"})
	if !errors.Is(err, store.ErrProjectFilesRecorded) {
		t.Errorf("second listing: err = %v, want ErrProjectFilesRecorded", err)
	}
}

func TestUploadBuildTwiceGivesTwoIndependentLinks(t *testing.T) {
	service, _ := newBuildTestService(t)
	apk := fakeAPK(t, "AndroidManifest.xml")

	first, err := service.UploadBuild(context.Background(), androidParams(), bytes.NewReader(apk))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.UploadBuild(context.Background(), androidParams(), bytes.NewReader(apk))
	if err != nil {
		t.Fatal(err)
	}
	if first.ShareToken == second.ShareToken {
		t.Error("identical uploads share a token; revoking one would revoke both")
	}
	if first.BlobHash != second.BlobHash {
		t.Error("identical bytes were stored under two hashes")
	}

	if err := service.DeleteBuild(context.Background(), buildTestAppId, first.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetSharedBuild(context.Background(), first.ShareToken); err == nil {
		t.Error("deleted build's link still resolves")
	}
	shared, err := service.GetSharedBuild(context.Background(), second.ShareToken)
	if err != nil {
		t.Fatalf("surviving build's link broke: %v", err)
	}
	file, err := service.OpenBuildFile(context.Background(), shared)
	if err != nil {
		t.Fatalf("surviving build's file is gone: %v", err)
	}
	file.Reader.Close()
}

func TestUploadBuildRejectsWhatIsNotAnAPK(t *testing.T) {
	service, repo := newBuildTestService(t)
	cases := map[string][]byte{
		"plain text":             []byte("definitely not an apk"),
		"zip without a manifest": fakeAPK(t, "README.md"),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := service.UploadBuild(context.Background(), androidParams(), bytes.NewReader(body))
			if !validation.IsValidationError(err) {
				t.Fatalf("err = %v, want a validation error", err)
			}
		})
	}
	if len(repo.builds) != 0 {
		t.Errorf("stored %d rows for rejected uploads", len(repo.builds))
	}
}

func TestUploadBuildRejectsAnOversizedBody(t *testing.T) {
	service, _ := newBuildTestService(t)
	t.Setenv("BUILD_MAX_SIZE_MB", "1")
	oversized := io.LimitReader(zeroReader{}, (1<<20)+1)

	_, err := service.UploadBuild(context.Background(), androidParams(), oversized)
	if !errors.Is(err, ErrBuildTooLarge) {
		t.Fatalf("err = %v, want ErrBuildTooLarge", err)
	}
}

func TestUploadBuildValidatesItsMetadata(t *testing.T) {
	service, _ := newBuildTestService(t)
	apk := fakeAPK(t, "AndroidManifest.xml")

	ios := androidParams()
	ios.Platform = types.PlatformIOS
	badChannel := androidParams()
	badChannel.Channel = "../production"

	for name, params := range map[string]UploadBuildParams{"ios": ios, "channel with a separator": badChannel} {
		t.Run(name, func(t *testing.T) {
			_, err := service.UploadBuild(context.Background(), params, bytes.NewReader(apk))
			if !validation.IsValidationError(err) {
				t.Fatalf("err = %v, want a validation error", err)
			}
		})
	}
}

func TestGetSharedBuildRefusesMalformedTokens(t *testing.T) {
	service, _ := newBuildTestService(t)
	for _, token := range []string{"", "short", strings.Repeat("a", 44), strings.Repeat("/", 43)} {
		_, err := service.GetSharedBuild(context.Background(), token)
		var notFound *store.ErrResourceNotFound
		if !errors.As(err, &notFound) {
			t.Errorf("token %q: err = %v, want not found", token, err)
		}
	}
}

func TestBuildsAreUnavailableInStatelessMode(t *testing.T) {
	service := NewBuildService(nil, nil)
	if _, err := service.ListBuilds(context.Background(), buildTestAppId); !errors.Is(err, store.ErrNotSupportedInStatelessMode) {
		t.Errorf("list: err = %v", err)
	}
	if _, err := service.UploadBuild(context.Background(), androidParams(), strings.NewReader("x")); !errors.Is(err, store.ErrNotSupportedInStatelessMode) {
		t.Errorf("upload: err = %v", err)
	}
}

func TestTruncateUTF8KeepsRunesWhole(t *testing.T) {
	value := strings.Repeat("é", 200) // 400 bytes
	got := truncateUTF8(value, 255)
	if len(got) > 255 || !strings.HasPrefix(value, got) || len(got)%2 != 0 {
		t.Errorf("truncateUTF8 split a rune: %d bytes", len(got))
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}
