package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
	"xprem/internal/database"
	"xprem/internal/database/postgres/pgdb"
	"xprem/internal/types"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type PostgresBuildJobStore struct {
	engine *database.Engine
}

func NewPostgresBuildJobStore(engine *database.Engine) *PostgresBuildJobStore {
	return &PostgresBuildJobStore{engine: engine}
}

func buildJobNotFound(jobId int64) error {
	return &ErrResourceNotFound{Resource: "build job", Identifier: strconv.FormatInt(jobId, 10)}
}

// InsertBuildJob stores job and fills in the id and creation time.
func (s *PostgresBuildJobStore) InsertBuildJob(ctx context.Context, job *types.BuildJob) error {
	env, err := json.Marshal(nonNilEnv(job.Env))
	if err != nil {
		return fmt.Errorf("failed to encode the build environment: %w", err)
	}
	details, err := json.Marshal(job.Details)
	if err != nil {
		return fmt.Errorf("failed to encode the build details: %w", err)
	}
	row, err := s.engine.Queries.InsertBuildJob(ctx, pgdb.InsertBuildJobParams{
		AppID:         ToPgUUID(job.AppId),
		Platform:      string(job.Platform),
		Channel:       job.Channel,
		Profile:       job.Profile,
		SourceHash:    &job.SourceHash,
		SourceSize:    job.SourceSize,
		Env:           env,
		GradleCommand: job.GradleCommand,
		Details:       details,
		RequestedBy:   nilIfEmpty(job.RequestedBy),
	})
	if err != nil {
		return fmt.Errorf("failed to insert build job: %w", err)
	}
	job.Id = row.ID
	job.CreatedAt = row.CreatedAt.Time
	return nil
}

func (s *PostgresBuildJobStore) GetBuildJobs(ctx context.Context, appId string, limit int32) ([]types.BuildJob, error) {
	rows, err := s.engine.Queries.GetBuildJobsByAppID(ctx, pgdb.GetBuildJobsByAppIDParams{AppID: ToPgUUID(appId), MaxRows: limit})
	if err != nil {
		return nil, fmt.Errorf("failed to list build jobs: %w", err)
	}
	jobs := make([]types.BuildJob, len(rows))
	for i, row := range rows {
		jobs[i] = buildJobFromRow(pgdb.GetBuildJobByIDRow(row))
	}
	return jobs, nil
}

func (s *PostgresBuildJobStore) GetBuildJob(ctx context.Context, appId string, jobId int64) (*types.BuildJob, error) {
	row, err := s.engine.Queries.GetBuildJobByID(ctx, pgdb.GetBuildJobByIDParams{AppID: ToPgUUID(appId), ID: jobId})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, buildJobNotFound(jobId)
		}
		return nil, fmt.Errorf("failed to look up build job: %w", err)
	}
	job := buildJobFromRow(row)
	return &job, nil
}

func (s *PostgresBuildJobStore) GetBuildJobForRun(ctx context.Context, jobId int64) (*types.BuildJob, error) {
	row, err := s.engine.Queries.GetBuildJobForRun(ctx, jobId)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, buildJobNotFound(jobId)
		}
		return nil, fmt.Errorf("failed to look up build job: %w", err)
	}
	job := types.BuildJob{
		Id:              row.ID,
		AppId:           row.AppID.String(),
		Platform:        types.Platform(row.Platform),
		Channel:         row.Channel,
		Profile:         row.Profile,
		Status:          types.BuildJobStatus(row.Status),
		CancelRequested: row.CancelRequested,
		SourceHash:      derefString(row.SourceHash),
		SourceSize:      row.SourceSize,
		GradleCommand:   row.GradleCommand,
		RequestedBy:     derefString(row.RequestedBy),
	}
	_ = json.Unmarshal(row.Env, &job.Env)
	_ = json.Unmarshal(row.Details, &job.Details)
	return &job, nil
}

func (s *PostgresBuildJobStore) StartBuildJob(ctx context.Context, jobId int64) (bool, error) {
	tag, err := s.engine.Queries.StartBuildJob(ctx, jobId)
	if err != nil {
		return false, fmt.Errorf("failed to start build job: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func (s *PostgresBuildJobStore) AppendBuildJobLog(ctx context.Context, jobId int64, chunk string, maxLogSize int) (bool, error) {
	cancelRequested, err := s.engine.Queries.AppendBuildJobLog(ctx, pgdb.AppendBuildJobLogParams{
		MaxLogSize: int32(maxLogSize),
		Chunk:      chunk,
		ID:         jobId,
	})
	if err != nil {
		return false, fmt.Errorf("failed to append to the build log: %w", err)
	}
	return cancelRequested, nil
}

func (s *PostgresBuildJobStore) GetBuildJobLog(ctx context.Context, appId string, jobId int64, fromChar int) (*types.BuildJobLog, error) {
	row, err := s.engine.Queries.GetBuildJobLog(ctx, pgdb.GetBuildJobLogParams{
		FromChar: int32(fromChar),
		AppID:    ToPgUUID(appId),
		ID:       jobId,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, buildJobNotFound(jobId)
		}
		return nil, fmt.Errorf("failed to read the build log: %w", err)
	}
	return &types.BuildJobLog{Chunk: row.LogChunk, Length: int(row.LogLength), Status: types.BuildJobStatus(row.Status)}, nil
}

func (s *PostgresBuildJobStore) FinishBuildJob(ctx context.Context, jobId int64, status types.BuildJobStatus, errorMessage string, buildId *int64) error {
	if _, err := s.engine.Queries.FinishBuildJob(ctx, pgdb.FinishBuildJobParams{
		Status:  string(status),
		Error:   nilIfEmpty(errorMessage),
		BuildID: buildId,
		ID:      jobId,
	}); err != nil {
		return fmt.Errorf("failed to finish build job: %w", err)
	}
	return nil
}

func (s *PostgresBuildJobStore) RequestBuildJobCancel(ctx context.Context, appId string, jobId int64) (bool, error) {
	_, err := s.engine.Queries.RequestBuildJobCancel(ctx, pgdb.RequestBuildJobCancelParams{AppID: ToPgUUID(appId), ID: jobId})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Unknown or already finished: nothing to stop.
			return false, nil
		}
		return false, fmt.Errorf("failed to cancel build job: %w", err)
	}
	return true, nil
}

func (s *PostgresBuildJobStore) FailStaleBuildJobs(ctx context.Context, staleFor time.Duration) ([]types.BuildJob, error) {
	rows, err := s.engine.Queries.FailStaleBuildJobs(ctx, staleFor.Seconds())
	if err != nil {
		return nil, fmt.Errorf("failed to fail stale build jobs: %w", err)
	}
	jobs := make([]types.BuildJob, len(rows))
	for i, row := range rows {
		jobs[i] = types.BuildJob{Id: row.ID, AppId: row.AppID.String(), SourceHash: derefString(row.SourceHash)}
	}
	return jobs, nil
}

func (s *PostgresBuildJobStore) ClearBuildJobSource(ctx context.Context, appId string, jobId int64) error {
	if _, err := s.engine.Queries.ClearBuildJobSource(ctx, pgdb.ClearBuildJobSourceParams{AppID: ToPgUUID(appId), ID: jobId}); err != nil {
		return fmt.Errorf("failed to clear the build job source: %w", err)
	}
	return nil
}

func (s *PostgresBuildJobStore) CountBuildJobsUsingSource(ctx context.Context, appId, sourceHash string, exceptJobId int64) (int64, error) {
	count, err := s.engine.Queries.CountBuildJobsUsingSource(ctx, pgdb.CountBuildJobsUsingSourceParams{
		AppID:      ToPgUUID(appId),
		SourceHash: &sourceHash,
		ExceptID:   exceptJobId,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to count build jobs using the source: %w", err)
	}
	return count, nil
}

func buildJobFromRow(row pgdb.GetBuildJobByIDRow) types.BuildJob {
	job := types.BuildJob{
		Id:              row.ID,
		AppId:           row.AppID.String(),
		Platform:        types.Platform(row.Platform),
		Channel:         row.Channel,
		Profile:         row.Profile,
		Status:          types.BuildJobStatus(row.Status),
		CancelRequested: row.CancelRequested,
		SourceSize:      row.SourceSize,
		GradleCommand:   row.GradleCommand,
		Error:           derefString(row.Error),
		BuildId:         row.BuildID,
		RequestedBy:     derefString(row.RequestedBy),
		CreatedAt:       row.CreatedAt.Time,
		StartedAt:       timePtr(row.StartedAt),
		FinishedAt:      timePtr(row.FinishedAt),
	}
	_ = json.Unmarshal(row.Details, &job.Details)
	return job
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func nonNilEnv(env map[string]string) map[string]string {
	if env == nil {
		return map[string]string{}
	}
	return env
}
