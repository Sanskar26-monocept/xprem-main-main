-- +goose Up
-- +goose StatementBegin

-- One row per build requested with `eoas build --remote`: the server unpacks
-- the uploaded project, builds the APK itself and, on success, stores it as a
-- regular build (build_id). The row keeps the log so a finished or failed
-- run can still be read from the dashboard.
CREATE TABLE build_jobs (
    id BIGSERIAL PRIMARY KEY,
    app_id UUID NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    platform TEXT NOT NULL CHECK (platform IN ('android')),
    -- The channel the binary polls; an API key's branch rules judge the
    -- request against it, like a publish to that branch.
    channel TEXT NOT NULL,
    -- The eas.json build profile ("preview", "production", ...) the build ran.
    profile TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'canceled')),
    cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
    -- The uploaded project archive; NULL once it has been deleted.
    source_hash TEXT CHECK (source_hash IS NULL OR char_length(source_hash) = 43),
    source_size BIGINT NOT NULL CHECK (source_size > 0),
    -- Environment variables of the profile, exposed to the build only.
    env JSONB NOT NULL DEFAULT '{}'::JSONB,
    gradle_command TEXT NOT NULL,
    -- What the CLI reports about the project (message, commit, branch, ...).
    details JSONB NOT NULL DEFAULT '{}'::JSONB,
    log TEXT NOT NULL DEFAULT '',
    error TEXT,
    build_id BIGINT REFERENCES builds (id) ON DELETE SET NULL,
    requested_by TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    started_at TIMESTAMP WITH TIME ZONE,
    finished_at TIMESTAMP WITH TIME ZONE,
    -- Refreshed while a build runs, so a job whose server died can be told
    -- apart from one that is merely slow.
    heartbeat_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX build_jobs_app_id_created_at_idx ON build_jobs (app_id, created_at DESC);
CREATE INDEX build_jobs_running_idx ON build_jobs (heartbeat_at) WHERE status = 'running';
CREATE INDEX build_jobs_source_idx ON build_jobs (app_id, source_hash) WHERE source_hash IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE build_jobs;

-- +goose StatementEnd
