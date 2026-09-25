-- +goose Up

-- A build's share link stops working once expires_at passes; the row stays so
-- the dashboard can still list the build as expired. Builds uploaded before
-- this column existed get a fresh retention window from the moment the
-- migration runs, rather than expiring on their upload date.
ALTER TABLE builds ADD COLUMN expires_at TIMESTAMP WITH TIME ZONE;
UPDATE builds SET expires_at = CURRENT_TIMESTAMP + INTERVAL '15 days';
ALTER TABLE builds ALTER COLUMN expires_at SET NOT NULL;

-- +goose Down

ALTER TABLE builds DROP COLUMN expires_at;
