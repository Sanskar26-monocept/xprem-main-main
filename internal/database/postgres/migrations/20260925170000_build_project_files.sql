-- +goose Up

-- The files of the project a build was made from, as the uploading CLI lists
-- them: paths only, never contents. Sent once after the upload; NULL for
-- builds whose CLI did not send it. Kept off the list queries, which select
-- their columns by name.
ALTER TABLE builds ADD COLUMN project_files TEXT[];

-- +goose Down

ALTER TABLE builds DROP COLUMN project_files;
