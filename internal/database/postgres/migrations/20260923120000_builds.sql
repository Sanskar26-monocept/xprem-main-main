-- +goose Up
-- +goose StatementBegin

-- One row per native binary uploaded by `eoas build`. The file itself is a
-- content-addressed object at {appId}/cas/{blob_hash}; the row only carries
-- what the dashboard lists and the unguessable token its share link names.
CREATE TABLE builds (
    id BIGSERIAL PRIMARY KEY,
    app_id UUID NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    platform TEXT NOT NULL CHECK (platform IN ('android', 'ios')),
    -- The channel the binary polls, which is also the branch an API key's
    -- access rules judge the upload against.
    channel TEXT NOT NULL,
    runtime_version TEXT,
    app_version TEXT,
    version_code TEXT,
    message TEXT,
    commit_hash TEXT,
    file_name TEXT NOT NULL,
    blob_hash TEXT NOT NULL CHECK (char_length(blob_hash) = 43),
    size BIGINT NOT NULL CHECK (size > 0),
    share_token TEXT NOT NULL UNIQUE,
    uploaded_by TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX builds_app_id_created_at_idx ON builds (app_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE builds;

-- +goose StatementEnd
