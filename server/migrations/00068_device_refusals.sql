-- +goose Up

-- What a device took and never showed (ADR 0064): its decoder claimed the
-- picture, had the data and put out nothing. That picture is not sent to it
-- again. chain: the chain that made it, '' the file's own picture.
CREATE TABLE device_refusals (
    device_id BLOB    NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    chain     TEXT    NOT NULL CHECK (length(chain) <= 128),
    codec     TEXT    NOT NULL CHECK (length(codec) BETWEEN 1 AND 32),
    bit_depth INTEGER NOT NULL DEFAULT 0,
    hdr       TEXT    NOT NULL DEFAULT '' CHECK (length(hdr) <= 16),
    decoder   TEXT    NOT NULL DEFAULT '' CHECK (length(decoder) <= 100),
    seen_at   INTEGER NOT NULL,
    times     INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (device_id, chain, codec, bit_depth, hdr)
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE device_refusals;
