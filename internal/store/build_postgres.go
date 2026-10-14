package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"xprem/internal/database"
	"xprem/internal/database/postgres/pgdb"
	"xprem/internal/types"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrProjectFilesRecorded refuses a second project listing for a build.
var ErrProjectFilesRecorded = errors.New("the build's project files are already recorded")

type PostgresBuildStore struct {
	engine *database.Engine
}

func NewPostgresBuildStore(engine *database.Engine) *PostgresBuildStore {
	return &PostgresBuildStore{
		engine: engine,
	}
}

// InsertBuild stores build and fills in the id and creation time the
// database assigned.
func (s *PostgresBuildStore) InsertBuild(ctx context.Context, build *types.Build) error {
	row, err := s.engine.Queries.InsertBuild(ctx, pgdb.InsertBuildParams{
		AppID:           ToPgUUID(build.AppId),
		Platform:        string(build.Platform),
		Channel:         build.Channel,
		RuntimeVersion:  nilIfEmpty(build.RuntimeVersion),
		AppVersion:      nilIfEmpty(build.AppVersion),
		VersionCode:     nilIfEmpty(build.VersionCode),
		Message:         nilIfEmpty(build.Message),
		CommitHash:      nilIfEmpty(build.CommitHash),
		FileName:        build.FileName,
		BlobHash:        build.BlobHash,
		Size:            build.Size,
		ShareToken:      build.ShareToken,
		UploadedBy:      nilIfEmpty(build.UploadedBy),
		ExpiresAt:       pgtype.Timestamptz{Time: build.ExpiresAt.UTC(), Valid: true},
		BuildProfile:    nilIfEmpty(build.BuildProfile),
		GitBranch:       nilIfEmpty(build.GitBranch),
		GitDirty:        build.GitDirty,
		SdkVersion:      nilIfEmpty(build.SdkVersion),
		CliVersion:      nilIfEmpty(build.CliVersion),
		BuildHost:       nilIfEmpty(build.BuildHost),
		BuildDurationMs: build.BuildDurationMs,
	})
	if err != nil {
		return fmt.Errorf("failed to insert build: %w", err)
	}
	build.Id = row.ID
	build.CreatedAt = row.CreatedAt.Time
	return nil
}

func (s *PostgresBuildStore) GetBuilds(ctx context.Context, appId string, limit int32) ([]types.Build, error) {
	rows, err := s.engine.Queries.GetBuildsByAppID(ctx, pgdb.GetBuildsByAppIDParams{
		AppID:   ToPgUUID(appId),
		MaxRows: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list builds: %w", err)
	}
	builds := make([]types.Build, len(rows))
	for i, row := range rows {
		builds[i] = buildFromRow(row, "")
	}
	return builds, nil
}

// GetBuild returns one build of appId; a build id is only reachable through
// its own app.
func (s *PostgresBuildStore) GetBuild(ctx context.Context, appId string, buildId int64) (*types.Build, error) {
	row, err := s.engine.Queries.GetBuildByID(ctx, pgdb.GetBuildByIDParams{
		AppID: ToPgUUID(appId),
		ID:    buildId,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ErrResourceNotFound{Resource: "build", Identifier: strconv.FormatInt(buildId, 10)}
		}
		return nil, fmt.Errorf("failed to look up build: %w", err)
	}
	return buildFromAppRow(pgdb.GetBuildByShareTokenRow(row)), nil
}

func (s *PostgresBuildStore) GetBuildByShareToken(ctx context.Context, shareToken string) (*types.Build, error) {
	row, err := s.engine.Queries.GetBuildByShareToken(ctx, shareToken)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ErrResourceNotFound{Resource: "build", Identifier: "share link"}
		}
		return nil, fmt.Errorf("failed to look up build: %w", err)
	}
	return buildFromAppRow(row), nil
}

// SetBuildProjectFiles records the project listing of a build once;
// ErrProjectFilesRecorded when it already has one.
func (s *PostgresBuildStore) SetBuildProjectFiles(ctx context.Context, appId string, buildId int64, files []string) error {
	tag, err := s.engine.Queries.SetBuildProjectFiles(ctx, pgdb.SetBuildProjectFilesParams{
		ProjectFiles: files,
		AppID:        ToPgUUID(appId),
		ID:           buildId,
	})
	if err != nil {
		return fmt.Errorf("failed to store the project files: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetBuildProjectFiles(ctx, appId, buildId); err != nil {
			return err
		}
		return ErrProjectFilesRecorded
	}
	return nil
}

// GetBuildProjectFiles returns the project listing of a build, nil when none
// was recorded.
func (s *PostgresBuildStore) GetBuildProjectFiles(ctx context.Context, appId string, buildId int64) ([]string, error) {
	files, err := s.engine.Queries.GetBuildProjectFiles(ctx, pgdb.GetBuildProjectFilesParams{
		AppID: ToPgUUID(appId),
		ID:    buildId,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ErrResourceNotFound{Resource: "build", Identifier: strconv.FormatInt(buildId, 10)}
		}
		return nil, fmt.Errorf("failed to read the project files: %w", err)
	}
	return files, nil
}

func (s *PostgresBuildStore) DeleteBuild(ctx context.Context, appId string, buildId int64) error {
	tag, err := s.engine.Queries.DeleteBuildByID(ctx, pgdb.DeleteBuildByIDParams{
		AppID: ToPgUUID(appId),
		ID:    buildId,
	})
	if err != nil {
		return fmt.Errorf("failed to delete build: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return &ErrResourceNotFound{Resource: "build", Identifier: strconv.FormatInt(buildId, 10)}
	}
	return nil
}

// GetExpiredBuilds returns up to limit builds past their expiry whose stored
// file has not been removed yet, oldest expiry first.
func (s *PostgresBuildStore) GetExpiredBuilds(ctx context.Context, limit int32) ([]types.ExpiredBuild, error) {
	rows, err := s.engine.Queries.GetExpiredUnpurgedBuilds(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list expired builds: %w", err)
	}
	builds := make([]types.ExpiredBuild, len(rows))
	for i, row := range rows {
		builds[i] = types.ExpiredBuild{Id: row.ID, AppId: row.AppID.String(), BlobHash: row.BlobHash, Size: row.Size}
	}
	return builds, nil
}

// CountBuildBlobReferences counts the builds (other than exceptBuildId) that
// are not purged yet and the updates that still use the stored file.
func (s *PostgresBuildStore) CountBuildBlobReferences(ctx context.Context, appId, blobHash string, exceptBuildId int64) (int64, error) {
	count, err := s.engine.Queries.CountBuildBlobReferences(ctx, pgdb.CountBuildBlobReferencesParams{
		AppID:         ToPgUUID(appId),
		BlobHash:      blobHash,
		ExceptBuildID: exceptBuildId,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to count references to the build file: %w", err)
	}
	return count, nil
}

// MarkBuildPurged records that the build's stored file is gone and keeps the
// archive's file listing in its place. The row and its metadata stay.
func (s *PostgresBuildStore) MarkBuildPurged(ctx context.Context, appId string, buildId int64, contents []types.BuildEntry) error {
	snapshot, err := json.Marshal(contents)
	if err != nil {
		return fmt.Errorf("failed to encode the build contents: %w", err)
	}
	if _, err := s.engine.Queries.MarkBuildPurged(ctx, pgdb.MarkBuildPurgedParams{
		Contents: snapshot,
		AppID:    ToPgUUID(appId),
		ID:       buildId,
	}); err != nil {
		return fmt.Errorf("failed to mark the build as purged: %w", err)
	}
	return nil
}

// GetBuildContentsSnapshot returns the file listing kept when the build was
// purged; purged is false while the build's file is still stored.
func (s *PostgresBuildStore) GetBuildContentsSnapshot(ctx context.Context, appId string, buildId int64) (entries []types.BuildEntry, purged bool, err error) {
	row, err := s.engine.Queries.GetBuildContentsSnapshot(ctx, pgdb.GetBuildContentsSnapshotParams{
		AppID: ToPgUUID(appId),
		ID:    buildId,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, &ErrResourceNotFound{Resource: "build", Identifier: strconv.FormatInt(buildId, 10)}
		}
		return nil, false, fmt.Errorf("failed to read the build contents: %w", err)
	}
	if !row.Purged {
		return nil, false, nil
	}
	entries = []types.BuildEntry{}
	if len(row.Contents) > 0 {
		if err := json.Unmarshal(row.Contents, &entries); err != nil {
			return nil, true, fmt.Errorf("failed to decode the build contents: %w", err)
		}
	}
	return entries, true, nil
}

// buildFromAppRow maps a build joined with its app's name; GetBuildByIDRow
// converts to it, having the same columns.
func buildFromAppRow(row pgdb.GetBuildByShareTokenRow) *types.Build {
	build := buildFromRow(pgdb.GetBuildsByAppIDRow{
		ID:              row.ID,
		AppID:           row.AppID,
		Platform:        row.Platform,
		Channel:         row.Channel,
		RuntimeVersion:  row.RuntimeVersion,
		AppVersion:      row.AppVersion,
		VersionCode:     row.VersionCode,
		Message:         row.Message,
		CommitHash:      row.CommitHash,
		FileName:        row.FileName,
		BlobHash:        row.BlobHash,
		Size:            row.Size,
		ShareToken:      row.ShareToken,
		UploadedBy:      row.UploadedBy,
		CreatedAt:       row.CreatedAt,
		ExpiresAt:       row.ExpiresAt,
		BuildProfile:    row.BuildProfile,
		GitBranch:       row.GitBranch,
		GitDirty:        row.GitDirty,
		SdkVersion:      row.SdkVersion,
		CliVersion:      row.CliVersion,
		BuildHost:       row.BuildHost,
		BuildDurationMs: row.BuildDurationMs,
	}, row.AppName)
	return &build
}

func buildFromRow(row pgdb.GetBuildsByAppIDRow, appName string) types.Build {
	return types.Build{
		Id:             row.ID,
		AppId:          row.AppID.String(),
		AppName:        appName,
		Platform:       types.Platform(row.Platform),
		Channel:        row.Channel,
		RuntimeVersion: derefString(row.RuntimeVersion),
		AppVersion:     derefString(row.AppVersion),
		VersionCode:    derefString(row.VersionCode),
		Message:        derefString(row.Message),
		CommitHash:     derefString(row.CommitHash),
		FileName:       row.FileName,
		BlobHash:       row.BlobHash,
		Size:           row.Size,
		ShareToken:     row.ShareToken,
		UploadedBy:     derefString(row.UploadedBy),
		CreatedAt:      row.CreatedAt.Time,
		ExpiresAt:      row.ExpiresAt.Time,
		BuildDetails: types.BuildDetails{
			BuildProfile:    derefString(row.BuildProfile),
			GitBranch:       derefString(row.GitBranch),
			GitDirty:        row.GitDirty,
			SdkVersion:      derefString(row.SdkVersion),
			CliVersion:      derefString(row.CliVersion),
			BuildHost:       derefString(row.BuildHost),
			BuildDurationMs: row.BuildDurationMs,
		},
	}
}

func nilIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
