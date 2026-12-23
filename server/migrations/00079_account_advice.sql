-- +goose Up

-- Titles one account advises to another of this server, with an optional note.
-- One row per sender, receiver and title: advised again, it is the same row.
-- Set aside by its receiver, it stays so (dismissed_at) until it is forgotten
-- with age. The receiver's rights are looked at when it reads, never here.
CREATE TABLE account_advice (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    from_account BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    to_account   BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    item_id      BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    note         TEXT    NOT NULL DEFAULT '' CHECK (length(note) <= 280),
    -- Times it was sent, the first included: what bounds a day's sends.
    sends        INTEGER NOT NULL DEFAULT 1 CHECK (sends > 0),
    sent_at      INTEGER NOT NULL,
    dismissed_at INTEGER,
    UNIQUE (from_account, to_account, item_id),
    CHECK (from_account <> to_account)
) STRICT, WITHOUT ROWID;
CREATE INDEX account_advice_received ON account_advice (to_account, sent_at DESC) WHERE dismissed_at IS NULL;
CREATE INDEX account_advice_sent ON account_advice (from_account, sent_at);
CREATE INDEX account_advice_item ON account_advice (item_id);

-- +goose Down
DROP TABLE account_advice;
