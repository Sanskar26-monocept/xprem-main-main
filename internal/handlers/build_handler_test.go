package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"xprem/internal/services"
	"xprem/internal/store"
	"xprem/internal/types"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
)

// oneBuildRepo resolves a single share token to its build.
type oneBuildRepo struct {
	build types.Build
}

func (r *oneBuildRepo) InsertBuild(context.Context, *types.Build) error { return nil }

func (r *oneBuildRepo) GetBuilds(context.Context, string, int32) ([]types.Build, error) {
	return []types.Build{r.build}, nil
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
}

func TestExpiredShareLinkNoLongerServesTheBuild(t *testing.T) {
	build := shareTestBuild(time.Now().Add(-time.Minute))
	h := NewBuildHandler(services.NewBuildService(&oneBuildRepo{build: build}, nil), nil)

	page := serveShare(h.SharedBuildPageHandler, build, "/install/x")
	assert.Equal(t, http.StatusGone, page.Code)
	assert.Contains(t, page.Body.String(), "Link expired")
	assert.NotContains(t, page.Body.String(), "Download APK")

	download := serveShare(h.DownloadSharedBuildHandler, build, "/install/x/download")
	assert.Equal(t, http.StatusGone, download.Code)
	assert.Empty(t, download.Header().Get("Content-Disposition"), "no file is offered")
}

func TestBuildResponseReportsExpiry(t *testing.T) {
	assert.False(t, NewBuildResponse(shareTestBuild(time.Now().Add(time.Hour))).Expired)
	assert.True(t, NewBuildResponse(shareTestBuild(time.Now().Add(-time.Hour))).Expired)
}
