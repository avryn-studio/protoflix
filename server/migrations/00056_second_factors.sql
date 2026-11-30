-- +goose Up

-- Double authentication (ADR 0060): the TOTP secret of an account and its
-- recovery codes left, both sealed by the server's key (secretbox, bound to
-- the account). enabled_at is null while the person has not yet given a first
-- right code. last_step keeps a code from serving twice. Gone with the account.
CREATE TABLE second_factors (
    account_id      BLOB    PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    secret_sealed   BLOB    NOT NULL,
    recovery_sealed BLOB    NOT NULL,
    last_step       INTEGER NOT NULL DEFAULT 0,
    enabled_at      INTEGER,
    created_at      INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE second_factors;
