-- +goose Up

-- Secrets of the links sealed (review of links v2, B4): the hash of an invitation's secret is
-- the key of the proof the accepting server makes, and a link's seed makes its meeting
-- tokens. In clear, a copy of the database (a backup) was enough to accept an invitation not
-- used yet. They go, sealed with the secrets key, into these columns (associated data
-- "federation_invites/secret_sealed/<id>" and "federation_links/meet_seed_sealed/<id>").
-- secret_sha256 must stay 32 unique bytes: it holds random bytes once sealed. The server
-- seals what is still clear at its next start (federation/sqlstore).
ALTER TABLE federation_invites ADD COLUMN secret_sealed BLOB;
ALTER TABLE federation_links ADD COLUMN meet_seed_sealed BLOB;

-- +goose Down
ALTER TABLE federation_links DROP COLUMN meet_seed_sealed;
ALTER TABLE federation_invites DROP COLUMN secret_sealed;
