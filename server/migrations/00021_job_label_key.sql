-- +goose Up

-- What a job is, for a client that says it in its own language; label stays
-- for those that do not know the key. Jobs from before this have no key.
ALTER TABLE jobs ADD COLUMN label_key TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN label_params TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(label_params));

-- +goose Down
ALTER TABLE jobs DROP COLUMN label_params;
ALTER TABLE jobs DROP COLUMN label_key;
