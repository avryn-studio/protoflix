-- +goose Up
-- The person named the route themself: a torrent sent to the debrid service on
-- purpose never goes to the BitTorrent module by itself (ADR 0017).
ALTER TABLE downloads ADD COLUMN route_chosen INTEGER NOT NULL DEFAULT 0 CHECK (route_chosen IN (0, 1));

-- +goose Down
ALTER TABLE downloads DROP COLUMN route_chosen;
