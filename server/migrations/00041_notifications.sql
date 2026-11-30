-- +goose Up

-- Notifications (ADR 0034): what an administrator or an account hears of
-- without looking, kept a month for the apps that ask (GET
-- /api/v1/me/notifications). A kind and its parameters, never a sentence:
-- each app writes the words in its own language.
CREATE TABLE notifications (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    -- NULL: every administrator; otherwise the account it is for.
    account_id BLOB    REFERENCES accounts (id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    params     TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(params)),
    -- The same event is told once, whatever restarts or repeats it.
    dedupe_key TEXT    NOT NULL UNIQUE CHECK (length(dedupe_key) BETWEEN 1 AND 300),
    at         INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX notifications_account ON notifications (account_id, id);
CREATE INDEX notifications_at ON notifications (at);

-- A phone that receives push through the relay (ADR 0034): its handle at the
-- relay and the key its notifications are encrypted with, sealed with the
-- server's secret key. One per device; gone with the device.
CREATE TABLE push_targets (
    device_id  BLOB    PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    handle     TEXT    NOT NULL CHECK (length(handle) BETWEEN 8 AND 200),
    key_sealed BLOB    NOT NULL,
    created_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX push_targets_account ON push_targets (account_id);

-- +goose Down
DROP TABLE push_targets;
DROP TABLE notifications;
