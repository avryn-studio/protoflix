-- +goose Up
-- Links v2 (audit V1, 6.1 and 6.2): a seed both servers draw from the
-- invitation's secret, which never travels after the code, for the tokens of
-- the meeting point; and when the account was told the other server no
-- longer answers (a dead link reported once).
ALTER TABLE federation_links ADD COLUMN meet_seed BLOB;
ALTER TABLE federation_links ADD COLUMN dead_notified_at INTEGER;

-- +goose Down
ALTER TABLE federation_links DROP COLUMN dead_notified_at;
ALTER TABLE federation_links DROP COLUMN meet_seed;
