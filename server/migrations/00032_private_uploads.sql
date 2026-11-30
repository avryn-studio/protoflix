-- +goose Up
-- « Ma bibliothèque » (ADR 0018): one library per account, and uploads in progress.
CREATE UNIQUE INDEX libraries_private_owner ON libraries (owner_account_id) WHERE owner_account_id IS NOT NULL;

CREATE TABLE private_uploads (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    filename   TEXT    NOT NULL CHECK (length(filename) BETWEEN 1 AND 255),
    size_bytes INTEGER NOT NULL CHECK (size_bytes > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX private_uploads_account ON private_uploads (account_id, created_at);
CREATE INDEX private_uploads_updated ON private_uploads (updated_at);

-- +goose Down
DROP TABLE private_uploads;
DROP INDEX libraries_private_owner;
