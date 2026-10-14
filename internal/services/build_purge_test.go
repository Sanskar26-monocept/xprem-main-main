package services

import (
	"bytes"
	"context"
	"reflect"
	"testing"
	"time"
	"xprem/internal/bucket"
	"xprem/internal/types"
)

// purgeBuildRepo adds the purge operations to the in-memory build repository.
// Builds listed in assetBlobs count as used by an update's assets.
type purgeBuildRepo struct {
	*fakeBuildRepo
	purged     map[int64]bool
	snapshots  map[int64][]types.BuildEntry
	assetBlobs map[string]bool
}

func newPurgeBuildRepo(repo *fakeBuildRepo) *purgeBuildRepo {
	return &purgeBuildRepo{fakeBuildRepo: repo, purged: map[int64]bool{}, snapshots: map[int64][]types.BuildEntry{}, assetBlobs: map[string]bool{}}
}

func (r *purgeBuildRepo) GetExpiredBuilds(_ context.Context, limit int32) ([]types.ExpiredBuild, error) {
	var out []types.ExpiredBuild
	for _, build := range r.builds {
		if build.IsExpired(time.Now()) && !r.purged[build.Id] && len(out) < int(limit) {
			out = append(out, types.ExpiredBuild{Id: build.Id, AppId: build.AppId, BlobHash: build.BlobHash, Size: build.Size})
		}
	}
	return out, nil
}

func (r *purgeBuildRepo) CountBuildBlobReferences(_ context.Context, _, blobHash string, exceptBuildId int64) (int64, error) {
	var count int64
	for _, build := range r.builds {
		if build.BlobHash == blobHash && build.Id != exceptBuildId && !r.purged[build.Id] {
			count++
		}
	}
	if r.assetBlobs[blobHash] {
		count++
	}
	return count, nil
}

func (r *purgeBuildRepo) MarkBuildPurged(_ context.Context, _ string, buildId int64, contents []types.BuildEntry) error {
	r.purged[buildId] = true
	r.snapshots[buildId] = contents
	return nil
}

func (r *purgeBuildRepo) GetBuildContentsSnapshot(_ context.Context, _ string, buildId int64) ([]types.BuildEntry, bool, error) {
	return r.snapshots[buildId], r.purged[buildId], nil
}

func newPurgeTestService(t *testing.T) (*BuildService, *purgeBuildRepo) {
	t.Helper()
	service, repo := newBuildTestService(t)
	purgeRepo := newPurgeBuildRepo(repo)
	service.buildRepo = purgeRepo
	return service, purgeRepo
}

func expireBuild(repo *purgeBuildRepo, buildId int64) {
	for i := range repo.builds {
		if repo.builds[i].Id == buildId {
			repo.builds[i].ExpiresAt = time.Now().Add(-time.Minute)
		}
	}
}

func uploadTestBuild(t *testing.T, service *BuildService, apk []byte) *types.Build {
	t.Helper()
	build, err := service.UploadBuild(context.Background(), androidParams(), bytes.NewReader(apk))
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}
	return build
}

func blobStored(t *testing.T, service *BuildService, build *types.Build) bool {
	t.Helper()
	exists, err := service.bucket.BlobExists(context.Background(), build.AppId, build.BlobHash)
	if err != nil {
		t.Fatal(err)
	}
	return exists
}

func TestPurgeRemovesTheFileOfAnExpiredBuildButKeepsWhatItsPageShows(t *testing.T) {
	service, repo := newPurgeTestService(t)
	ctx := context.Background()
	build := uploadTestBuild(t, service, fakeAPK(t, "AndroidManifest.xml"))
	if err := service.SetBuildProjectFiles(ctx, build.AppId, build.Channel, build.Id, []string{"App.js"}); err != nil {
		t.Fatal(err)
	}
	before, err := service.GetBuildContents(ctx, build.AppId, build.Id)
	if err != nil || len(before) == 0 {
		t.Fatalf("contents before expiry: %v (err %v)", before, err)
	}
	expireBuild(repo, build.Id)

	purged, err := service.PurgeExpiredBuilds(ctx)
	if err != nil || purged != 1 {
		t.Fatalf("purged %d (err %v), want 1", purged, err)
	}
	if blobStored(t, service, build) {
		t.Error("the file of the expired build is still stored")
	}
	if files, _ := service.GetBuildProjectFiles(ctx, build.AppId, build.Id); len(files) != 1 || files[0] != "App.js" {
		t.Errorf("project files changed: %v", files)
	}
	after, err := service.GetBuildContents(ctx, build.AppId, build.Id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Errorf("contents changed after the purge: before %v, after %v (err %v)", before, after, err)
	}
	listed, err := service.ListBuilds(ctx, build.AppId)
	if err != nil || len(listed) != 1 || listed[0].Id != build.Id || listed[0].Size != build.Size {
		t.Errorf("the expired build must stay listed with its metadata, got %v (err %v)", listed, err)
	}
	if again, err := service.PurgeExpiredBuilds(ctx); err != nil || again != 0 {
		t.Errorf("a second sweep purged %d (err %v), want 0", again, err)
	}
}

func TestPurgeLeavesBuildsThatHaveNotExpired(t *testing.T) {
	service, _ := newPurgeTestService(t)
	build := uploadTestBuild(t, service, fakeAPK(t, "AndroidManifest.xml"))

	purged, err := service.PurgeExpiredBuilds(context.Background())
	if err != nil || purged != 0 {
		t.Fatalf("purged %d (err %v), want 0", purged, err)
	}
	if !blobStored(t, service, build) {
		t.Error("the file of a live build was removed")
	}
}

func TestPurgeKeepsAFileThatAnotherLiveBuildStillUses(t *testing.T) {
	service, repo := newPurgeTestService(t)
	ctx := context.Background()
	apk := fakeAPK(t, "AndroidManifest.xml")
	old := uploadTestBuild(t, service, apk)
	rebuilt := uploadTestBuild(t, service, apk) // identical bytes, same stored file
	expireBuild(repo, old.Id)

	if _, err := service.PurgeExpiredBuilds(ctx); err != nil {
		t.Fatal(err)
	}
	if !blobStored(t, service, rebuilt) {
		t.Fatal("the shared file was removed while a live build still needs it")
	}
	if !repo.purged[old.Id] {
		t.Error("the expired build was not marked purged")
	}

	expireBuild(repo, rebuilt.Id)
	if _, err := service.PurgeExpiredBuilds(ctx); err != nil {
		t.Fatal(err)
	}
	if blobStored(t, service, rebuilt) {
		t.Error("the shared file stayed after its last build expired")
	}
}

func TestPurgeKeepsAFileThatUpdateAssetsUse(t *testing.T) {
	service, repo := newPurgeTestService(t)
	build := uploadTestBuild(t, service, fakeAPK(t, "AndroidManifest.xml"))
	repo.assetBlobs[build.BlobHash] = true
	expireBuild(repo, build.Id)

	if _, err := service.PurgeExpiredBuilds(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !blobStored(t, service, build) {
		t.Error("a file an update asset uses was removed")
	}
	if !repo.purged[build.Id] {
		t.Error("the build was not marked purged")
	}
}

func TestPurgeDoesNothingWithoutAPurgeCapableRepository(t *testing.T) {
	service, _ := newBuildTestService(t)
	if purged, err := service.PurgeExpiredBuilds(context.Background()); err != nil || purged != 0 {
		t.Fatalf("purged %d (err %v), want 0", purged, err)
	}
}

func TestContentsOfAnExpiredBuildStillReadBeforeItsPurge(t *testing.T) {
	service, repo := newPurgeTestService(t)
	build := uploadTestBuild(t, service, fakeAPK(t, "AndroidManifest.xml"))
	expireBuild(repo, build.Id)

	entries, err := service.GetBuildContents(context.Background(), build.AppId, build.Id)
	if err != nil || len(entries) == 0 {
		t.Fatalf("got %v (err %v), want the archive's files", entries, err)
	}
}

func TestPurgeOfABuildWhoseFileIsAlreadyGoneStillMarksIt(t *testing.T) {
	service, repo := newPurgeTestService(t)
	ctx := context.Background()
	build := uploadTestBuild(t, service, fakeAPK(t, "AndroidManifest.xml"))
	if err := service.bucket.(bucket.BlobDeleter).DeleteBlob(ctx, build.AppId, build.BlobHash); err != nil {
		t.Fatal(err)
	}
	expireBuild(repo, build.Id)

	if purged, err := service.PurgeExpiredBuilds(ctx); err != nil || purged != 1 {
		t.Fatalf("purged %d (err %v), want 1", purged, err)
	}
	entries, err := service.GetBuildContents(ctx, build.AppId, build.Id)
	if err != nil || entries == nil || len(entries) != 0 {
		t.Errorf("got %v (err %v), want an empty listing", entries, err)
	}
}
