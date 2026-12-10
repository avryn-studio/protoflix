-- +goose Up

-- The codes an administrator gives a member who forgot their password (ADR
-- 0056): kept here rather than in memory, so that a restart of the server
-- (an update, a power cut) no longer loses a code already handed over. Only
-- the code's SHA-256 is kept, one code per account, for a day; a used code is
-- deleted in the same transaction as the new password. The command's code
-- stays in the data folder's file.
CREATE TABLE password_resets (
    code_hash  TEXT    PRIMARY KEY CHECK (length(code_hash) = 64),
    account_id BLOB    NOT NULL UNIQUE REFERENCES accounts (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE password_resets;
