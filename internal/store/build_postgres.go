package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"xprem/internal/database"
	"xprem/internal/database/postgres/pgdb"
	"xprem/internal/types"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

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
		AppID:          ToPgUUID(build.AppId),
		Platform:       string(build.Platform),
		Channel:        build.Channel,
		RuntimeVersion: nilIfEmpty(build.RuntimeVersion),
		AppVersion:     nilIfEmpty(build.AppVersion),
		VersionCode:    nilIfEmpty(build.VersionCode),
		Message:        nilIfEmpty(build.Message),
		CommitHash:     nilIfEmpty(build.CommitHash),
		FileName:       build.FileName,
		BlobHash:       build.BlobHash,
		Size:           build.Size,
		ShareToken:     build.ShareToken,
		UploadedBy:     nilIfEmpty(build.UploadedBy),
		ExpiresAt:      pgtype.Timestamptz{Time: build.ExpiresAt.UTC(), Valid: true},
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
		builds[i] = types.Build{
			Id:             row.ID,
			AppId:          row.AppID.String(),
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
		}
	}
	return builds, nil
}

func (s *PostgresBuildStore) GetBuildByShareToken(ctx context.Context, shareToken string) (*types.Build, error) {
	row, err := s.engine.Queries.GetBuildByShareToken(ctx, shareToken)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ErrResourceNotFound{Resource: "build", Identifier: "share link"}
		}
		return nil, fmt.Errorf("failed to look up build: %w", err)
	}
	return &types.Build{
		Id:             row.ID,
		AppId:          row.AppID.String(),
		AppName:        row.AppName,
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
	}, nil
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
