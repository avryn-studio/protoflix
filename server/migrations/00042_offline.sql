-- +goose Up

-- Offline copies (mobile plan, step 7): a film or an episode kept on a phone,
-- to watch without a network. A right of its own, off by default, on for
-- administrators: a copy leaves the server's control.
ALTER TABLE account_policies ADD COLUMN offline_allowed INTEGER NOT NULL DEFAULT 0 CHECK (offline_allowed IN (0, 1));
UPDATE account_policies SET offline_allowed = 1 WHERE account_id IN (SELECT id FROM accounts WHERE role = 'admin');

-- One copy asked by an account. "original": the file itself, which the phone
-- plays as it is; "converted": an MP4 made for it by a job, kept in the cache
-- until the account removes the copy. Gone with the file, the item or the account.
CREATE TABLE offline_copies (
    id          BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id  BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    item_id     BLOB    NOT NULL REFERENCES media_items (id) ON DELETE CASCADE,
    file_id     BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    version_id  BLOB    NOT NULL CHECK (length(version_id) = 16),
    mode        TEXT    NOT NULL CHECK (mode IN ('original', 'converted')),
    quality     TEXT    NOT NULL CHECK (quality IN ('original', 'high', 'medium', 'low')),
    state       TEXT    NOT NULL CHECK (state IN ('preparing', 'ready', 'failed')),
    job_id      BLOB    CHECK (job_id IS NULL OR length(job_id) = 16),
    size_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    error       TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    ready_at    INTEGER
) STRICT, WITHOUT ROWID;
CREATE INDEX offline_copies_account ON offline_copies (account_id, id);
CREATE UNIQUE INDEX offline_copies_once ON offline_copies (account_id, file_id, quality);

-- +goose Down
DROP TABLE offline_copies;
ALTER TABLE account_policies DROP COLUMN offline_allowed;
