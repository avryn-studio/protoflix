-- +goose Up

-- The remote service of an Android TV, paired once with a code it shows (ADR 0044, amendment of
-- 2026-12-13): the phones allowed on this TV then drive all its apps. The key is sealed. Gone with the TV.
CREATE TABLE tv_system_remotes (
    device_id          BLOB    PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    address            TEXT    NOT NULL,
    credential_sealed  BLOB    NOT NULL,
    created_at         INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE tv_system_remotes;
