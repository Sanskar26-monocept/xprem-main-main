-- +goose Up

-- Per-app switch for expo-observe ingestion: while paused, the server accepts
-- and drops that app's telemetry batches. Stored as "paused" so every existing
-- app, and any code path that does not know the column, keeps ingesting.
ALTER TABLE apps ADD COLUMN observe_ingestion_paused BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down

ALTER TABLE apps DROP COLUMN observe_ingestion_paused;
