package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"xprem/internal/services"
	"xprem/internal/store"
	"xprem/internal/types"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// oneBuildRepo resolves a single share token to its build.
type oneBuildRepo struct {
	build types.Build
}

func (r *oneBuildRepo) InsertBuild(context.Context, *types.Build) error { return nil }

func (r *oneBuildRepo) GetBuilds(context.Context, string, int32) ([]types.Build, error) {
	return []types.Build{r.build}, nil
}

func (r *oneBuildRepo) GetBuild(context.Context, string, int64) (*types.Build, error) {
	found := r.build
	return &found, nil
}

func (r *oneBuildRepo) SetBuildProjectFiles(context.Context, string, int64, []string) error {
	return store.ErrProjectFilesRecorded
}

func (r *oneBuildRepo) GetBuildProjectFiles(context.Context, string, int64) ([]string, error) {
	return nil, nil
}

func (r *oneBuildRepo) GetBuildByShareToken(_ context.Context, shareToken string) (*types.Build, error) {
	if shareToken != r.build.ShareToken {
		return nil, &store.ErrResourceNotFound{Resource: "build", Identifier: "share link"}
	}
	found := r.build
	return &found, nil
}

func (r *oneBuildRepo) DeleteBuild(context.Context, string, int64) error { return nil }

func shareTestBuild(expiresAt time.Time) types.Build {
	return types.Build{
		Id:         1,
		AppId:      paramsTestAppID,
		AppName:    "Demo",
		Platform:   types.PlatformAndroid,
		Channel:    "production",
		FileName:   "app-release.apk",
		Size:       2048,
		ShareToken: strings.Repeat("A", 43), // canonical base64url, as the lookup demands
		CreatedAt:  expiresAt.Add(-15 * 24 * time.Hour),
		ExpiresAt:  expiresAt,
	}
}

func serveShare(handler http.HandlerFunc, build types.Build, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = mux.SetURLVars(r, map[string]string{"TOKEN": build.ShareToken})
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

func TestSharePageShowsWhenTheLinkExpires(t *testing.T) {
	build := shareTestBuild(time.Now().Add(48 * time.Hour))
	h := NewBuildHandler(services.NewBuildService(&oneBuildRepo{build: build}, nil), nil)

	w := serveShare(h.SharedBuildPageHandler, build, "/install/x")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Link expires")
	assert.Contains(t, w.Body.String(), build.ExpiresAt.UTC().Format("2 Jan 2006"))
	assert.Contains(t, w.Body.String(), "Download APK")
	// A QR code of the page itself, inline since the CSP allows only data: images.
	assert.Contains(t, w.Body.String(), `<img src="data:image/png;base64,`)
}

func TestExpiredShareLinkNoLongerServesTheBuild(t *testing.T) {
	build := shareTestBuild(time.Now().Add(-time.Minute))
	h := NewBuildHandler(services.NewBuildService(&oneBuildRepo{build: build}, nil), nil)

	page := serveShare(h.SharedBuildPageHandler, build, "/install/x")
	assert.Equal(t, http.StatusGone, page.Code)
	assert.Contains(t, page.Body.String(), "Link expired")
	assert.NotContains(t, page.Body.String(), "Download APK")
	assert.NotContains(t, page.Body.String(), "data:image/png", "no code for a dead link")

	download := serveShare(h.DownloadSharedBuildHandler, build, "/install/x/download")
	assert.Equal(t, http.StatusGone, download.Code)
	assert.Empty(t, download.Header().Get("Content-Disposition"), "no file is offered")
}

func TestBuildResponseCarriesTheFileChecksumInHex(t *testing.T) {
	build := shareTestBuild(time.Now().Add(time.Hour))
	build.BlobHash = strings.Repeat("A", 43) // 32 zero bytes
	assert.Equal(t, strings.Repeat("0", 64), NewBuildResponse(build).FileSha256)
}

func TestParseBuildDetails(t *testing.T) {
	details, err := parseBuildDetails(url.Values{
		"buildProfile":    {"release"},
		"gitBranch":       {"main"},
		"gitDirty":        {"true"},
		"buildDurationMs": {"1137000"},
	})
	require.NoError(t, err)
	assert.Equal(t, "release", details.BuildProfile)
	require.NotNil(t, details.GitDirty)
	assert.True(t, *details.GitDirty)
	require.NotNil(t, details.BuildDurationMs)
	assert.Equal(t, int64(1137000), *details.BuildDurationMs)

	empty, err := parseBuildDetails(url.Values{})
	require.NoError(t, err)
	assert.Nil(t, empty.GitDirty, "an older CLI says nothing about the tree")
	assert.Nil(t, empty.BuildDurationMs)

	for _, bad := range []url.Values{{"gitDirty": {"maybe"}}, {"buildDurationMs": {"-5"}}, {"buildDurationMs": {"soon"}}} {
		_, err := parseBuildDetails(bad)
		assert.Error(t, err, "%v", bad)
	}
}

func TestUploadBuildProjectFilesHandler(t *testing.T) {
	build := shareTestBuild(time.Now().Add(time.Hour))
	h := NewBuildHandler(services.NewBuildService(&oneBuildRepo{build: build}, nil), nil)
	post := func(body string) int {
		r := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
		r = mux.SetURLVars(r, map[string]string{"APP_ID": paramsTestAppID, "BRANCH": build.Channel, "BUILD_ID": "1"})
		w := httptest.NewRecorder()
		h.UploadBuildProjectFilesHandler(w, r)
		return w.Code
	}

	assert.Equal(t, http.StatusBadRequest, post(`not json`))
	// The fake already holds a listing: a second one is refused.
	assert.Equal(t, http.StatusConflict, post(`{"files": ["app.json"]}`))
}

func TestBuildResponseReportsExpiry(t *testing.T) {
	assert.False(t, NewBuildResponse(shareTestBuild(time.Now().Add(time.Hour))).Expired)
	assert.True(t, NewBuildResponse(shareTestBuild(time.Now().Add(-time.Hour))).Expired)
}
