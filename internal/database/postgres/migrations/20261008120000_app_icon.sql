-- +goose Up

-- Per-app icon shown in the dashboard: a small square image stored as a data
-- URL. NULL means no icon, and the dashboard draws a letter tile instead.
ALTER TABLE apps ADD COLUMN icon TEXT;

-- +goose Down

ALTER TABLE apps DROP COLUMN icon;
