-- +goose Up
-- A link's bandwidth cap (ADR 0050): what the other server may draw from
-- this one, every stream and copy of the link together, in Mbit/s; 0 = none.
ALTER TABLE federation_links ADD COLUMN max_mbps INTEGER NOT NULL DEFAULT 0 CHECK (max_mbps BETWEEN 0 AND 1000);

-- +goose Down
ALTER TABLE federation_links DROP COLUMN max_mbps;
