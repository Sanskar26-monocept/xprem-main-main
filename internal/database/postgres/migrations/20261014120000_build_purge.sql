-- +goose Up
-- +goose StatementBegin

-- Once a build has expired the server removes its stored file and stamps
-- purged_at. The row stays so the dashboard still lists the build, and
-- contents keeps the file listing of the removed archive (paths and sizes, a
-- few KB) so the build's detail page reads the same as before.
ALTER TABLE builds ADD COLUMN purged_at TIMESTAMP WITH TIME ZONE;
ALTER TABLE builds ADD COLUMN contents JSONB;

-- The sweeper only looks at expired builds that are not purged yet.
CREATE INDEX builds_pending_purge_idx ON builds (expires_at) WHERE purged_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX builds_pending_purge_idx;
ALTER TABLE builds DROP COLUMN contents;
ALTER TABLE builds DROP COLUMN purged_at;

-- +goose StatementEnd
