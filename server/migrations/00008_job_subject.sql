-- +goose Up

-- What a job works on, as public ids (e.g. {"kind":"source","id":"src_…",
-- "library_id":"lib_…"}), so that clients link a job to a library without
-- parsing its label. Never a path or a secret.
ALTER TABLE jobs ADD COLUMN subject TEXT;

-- +goose Down
ALTER TABLE jobs DROP COLUMN subject;
