-- +goose Up

-- An account's wishes (V2, catalogue): films it does not have yet, picked
-- among a saga's missing works. Private to the account like its list
-- (authn-authz.md §7). Kept by the provider's id, with the title and year
-- the saga gave: a wish outlives the saga it came from, and once a work with
-- that id arrives it is the wish's work.
CREATE TABLE account_wishes (
    account_id    BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    provider      TEXT    NOT NULL CHECK (provider IN ('tmdb', 'imdb', 'tvdb')),
    external_id   TEXT    NOT NULL CHECK (length(external_id) BETWEEN 1 AND 32),
    title         TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    year          INTEGER,
    collection_id BLOB    REFERENCES collections (id) ON DELETE SET NULL,
    added_at      INTEGER NOT NULL,
    PRIMARY KEY (account_id, provider, external_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX account_wishes_recent ON account_wishes (account_id, added_at DESC);

-- +goose Down
DROP TABLE account_wishes;
