-- +goose Up
-- What a link's entry was when last written (ADR 0050): a catalogue read
-- again writes only what changed, a large library in seconds.
ALTER TABLE federation_ids ADD COLUMN digest BLOB;

-- +goose Down
ALTER TABLE federation_ids DROP COLUMN digest;
