-- +goose Up

-- How and where a build was made, as the uploading CLI reports it. Every
-- column is optional: CLIs from before this migration send none of it, and a
-- build uploaded without building (--skip-build) has no build time.
ALTER TABLE builds
    ADD COLUMN build_profile TEXT,
    ADD COLUMN git_branch TEXT,
    ADD COLUMN git_dirty BOOLEAN,
    ADD COLUMN sdk_version TEXT,
    ADD COLUMN cli_version TEXT,
    ADD COLUMN build_host TEXT,
    ADD COLUMN build_duration_ms BIGINT CHECK (build_duration_ms >= 0);

-- +goose Down

ALTER TABLE builds
    DROP COLUMN build_profile,
    DROP COLUMN git_branch,
    DROP COLUMN git_dirty,
    DROP COLUMN sdk_version,
    DROP COLUMN cli_version,
    DROP COLUMN build_host,
    DROP COLUMN build_duration_ms;
