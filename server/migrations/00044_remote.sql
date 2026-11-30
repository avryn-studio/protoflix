-- +goose Up

-- Driving a TV from a phone (ADR 0044). The account signed in on a TV drives
-- it without asking; another account needs the TV's "Accept" once, kept here
-- per TV. Gone with the TV or the account.
CREATE TABLE remote_grants (
    device_id   BLOB    NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    account_id  BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    granted_by  BLOB    REFERENCES accounts (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (device_id, account_id)
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE remote_grants;
