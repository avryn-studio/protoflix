-- +goose Up

-- "Ma liste": private to the account (authn-authz.md §7), top-level works only.
CREATE TABLE account_lists (
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    item_id    BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    added_at   INTEGER NOT NULL,
    PRIMARY KEY (account_id, item_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX account_lists_recent ON account_lists (account_id, added_at DESC, item_id DESC);

-- +goose Down
DROP TABLE account_lists;
