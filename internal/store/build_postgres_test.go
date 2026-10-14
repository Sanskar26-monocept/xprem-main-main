package store_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"xprem/internal/database"
	"xprem/internal/database/postgres/pgdb"
	"xprem/internal/store"
	"xprem/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildLifecyclePostgres(t *testing.T) {
	fixture := newRolloutFixture(t)
	dirty := false
	duration := int64(90_000)
	ctx := context.Background()
	builds := store.NewPostgresBuildStore(&database.Engine{Queries: pgdb.New(fixture.pool), DB: fixture.pool})

	first := &types.Build{
		AppId:          fixture.appId,
		Platform:       types.PlatformAndroid,
		Channel:        "production",
		RuntimeVersion: "1.0.0",
		AppVersion:     "1.2.0",
		VersionCode:    "12",
		Message:        "First",
		FileName:       "app-release.apk",
		BlobHash:       strings.Repeat("A", 43),
		Size:           1024,
		ShareToken:     strings.Repeat("a", 43),
		UploadedBy:     "ci",
		ExpiresAt:      time.Now().Add(15 * 24 * time.Hour).Truncate(time.Microsecond),
		BuildDetails: types.BuildDetails{
			BuildProfile:    "release",
			GitBranch:       "main",
			GitDirty:        &dirty,
			BuildDurationMs: &duration,
		},
	}
	require.NoError(t, builds.InsertBuild(ctx, first))
	assert.NotZero(t, first.Id)
	assert.False(t, first.CreatedAt.IsZero())

	// Optional fields left empty are stored as NULL and read back as "".
	second := &types.Build{
		AppId:      fixture.appId,
		Platform:   types.PlatformAndroid,
		Channel:    "staging",
		FileName:   "app-release.apk",
		BlobHash:   strings.Repeat("A", 43),
		Size:       1024,
		ShareToken: strings.Repeat("b", 43),
		ExpiresAt:  time.Now().Add(time.Hour),
	}
	require.NoError(t, builds.InsertBuild(ctx, second))

	listed, err := builds.GetBuilds(ctx, fixture.appId, 10)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, second.Id, listed[0].Id, "newest first")
	assert.Empty(t, listed[0].AppVersion)
	assert.Equal(t, "1.2.0", listed[1].AppVersion)
	assert.Equal(t, "ci", listed[1].UploadedBy)
	assert.True(t, first.ExpiresAt.Equal(listed[1].ExpiresAt), "expiry round-trips")
	assert.Equal(t, first.BuildDetails, listed[1].BuildDetails, "build details round-trip")
	assert.Nil(t, listed[0].GitDirty, "details left out stay unknown")

	files, err := builds.GetBuildProjectFiles(ctx, fixture.appId, first.Id)
	require.NoError(t, err)
	assert.Nil(t, files, "no listing sent yet")
	require.NoError(t, builds.SetBuildProjectFiles(ctx, fixture.appId, first.Id, []string{"app.json", "src/App.tsx"}))
	files, err = builds.GetBuildProjectFiles(ctx, fixture.appId, first.Id)
	require.NoError(t, err)
	assert.Equal(t, []string{"app.json", "src/App.tsx"}, files)
	require.ErrorIs(t, builds.SetBuildProjectFiles(ctx, fixture.appId, first.Id, []string{"x"}), store.ErrProjectFilesRecorded)
	require.NoError(t, builds.SetBuildProjectFiles(ctx, fixture.appId, second.Id, []string{}))
	files, err = builds.GetBuildProjectFiles(ctx, fixture.appId, second.Id)
	require.NoError(t, err)
	assert.NotNil(t, files, "an empty listing stays distinct from none")
	var missing *store.ErrResourceNotFound
	require.ErrorAs(t, builds.SetBuildProjectFiles(ctx, "00000000-0000-0000-0000-000000000000", first.Id, nil), &missing)

	byId, err := builds.GetBuild(ctx, fixture.appId, first.Id)
	require.NoError(t, err)
	assert.Equal(t, "rollout-store-test", byId.AppName)
	assert.Equal(t, "release", byId.BuildProfile)
	_, err = builds.GetBuild(ctx, "00000000-0000-0000-0000-000000000000", first.Id)
	var foreign *store.ErrResourceNotFound
	require.ErrorAs(t, err, &foreign, "a build id is only reachable through its own app")

	shared, err := builds.GetBuildByShareToken(ctx, first.ShareToken)
	require.NoError(t, err)
	assert.Equal(t, first.Id, shared.Id)
	assert.Equal(t, "rollout-store-test", shared.AppName)

	// The token column is unique: a collision must fail, not alias two builds.
	duplicate := *second
	require.Error(t, builds.InsertBuild(ctx, &duplicate))

	require.NoError(t, builds.DeleteBuild(ctx, fixture.appId, first.Id))
	_, err = builds.GetBuildByShareToken(ctx, first.ShareToken)
	var notFound *store.ErrResourceNotFound
	require.ErrorAs(t, err, &notFound)
	require.ErrorAs(t, builds.DeleteBuild(ctx, fixture.appId, first.Id), &notFound)

	// A build id is only reachable through its own app.
	require.ErrorAs(t, builds.DeleteBuild(ctx, "00000000-0000-0000-0000-000000000000", second.Id), &notFound)
}

func TestBuildPurgePostgres(t *testing.T) {
	fixture := newRolloutFixture(t)
	ctx := context.Background()
	builds := store.NewPostgresBuildStore(&database.Engine{Queries: pgdb.New(fixture.pool), DB: fixture.pool})
	sharedHash := strings.Repeat("S", 43)

	newBuild := func(token string, hash string, expiresAt time.Time) *types.Build {
		build := &types.Build{
			AppId:      fixture.appId,
			Platform:   types.PlatformAndroid,
			Channel:    "production",
			FileName:   "app-release.apk",
			BlobHash:   hash,
			Size:       1024,
			ShareToken: token,
			ExpiresAt:  expiresAt,
		}
		require.NoError(t, builds.InsertBuild(ctx, build))
		return build
	}
	expired := newBuild(strings.Repeat("c", 43), sharedHash, time.Now().Add(-time.Hour))
	live := newBuild(strings.Repeat("d", 43), sharedHash, time.Now().Add(time.Hour))
	require.NoError(t, builds.SetBuildProjectFiles(ctx, fixture.appId, expired.Id, []string{"App.js"}))

	// Only the expired build is up for removal.
	pending, err := builds.GetExpiredBuilds(ctx, 10)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, expired.Id, pending[0].Id)
	assert.Equal(t, fixture.appId, pending[0].AppId)
	assert.Equal(t, sharedHash, pending[0].BlobHash)

	// The live build still names the same file.
	references, err := builds.CountBuildBlobReferences(ctx, fixture.appId, sharedHash, expired.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 1, references)
	references, err = builds.CountBuildBlobReferences(ctx, fixture.appId, strings.Repeat("Z", 43), expired.Id)
	require.NoError(t, err)
	assert.Zero(t, references)

	// Before the purge there is no kept listing.
	_, purged, err := builds.GetBuildContentsSnapshot(ctx, fixture.appId, expired.Id)
	require.NoError(t, err)
	assert.False(t, purged)

	// Purging keeps the row, the project files and the archive's file listing,
	// and ends the pending list.
	listing := []types.BuildEntry{{Path: "classes.dex", Size: 10, CompressedSize: 4}}
	require.NoError(t, builds.MarkBuildPurged(ctx, fixture.appId, expired.Id, listing))
	pending, err = builds.GetExpiredBuilds(ctx, 10)
	require.NoError(t, err)
	assert.Empty(t, pending)
	kept, err := builds.GetBuild(ctx, fixture.appId, expired.Id)
	require.NoError(t, err)
	assert.Equal(t, expired.ShareToken, kept.ShareToken)
	files, err := builds.GetBuildProjectFiles(ctx, fixture.appId, expired.Id)
	require.NoError(t, err)
	assert.Equal(t, []string{"App.js"}, files)
	kept2, purged, err := builds.GetBuildContentsSnapshot(ctx, fixture.appId, expired.Id)
	require.NoError(t, err)
	assert.True(t, purged)
	assert.Equal(t, listing, kept2)

	// A purged build no longer counts as a reference to the file.
	references, err = builds.CountBuildBlobReferences(ctx, fixture.appId, sharedHash, live.Id)
	require.NoError(t, err)
	assert.Zero(t, references)
}
