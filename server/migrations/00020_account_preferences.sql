-- +goose Up

-- What an account prefers to hear and read, whatever the device.
CREATE TABLE account_preferences (
    account_id BLOB    PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    value      TEXT    NOT NULL CHECK (json_valid(value)),
    updated_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE account_preferences;
