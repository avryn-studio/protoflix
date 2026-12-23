-- +goose Up

-- Passages highlighted in a book, each with a note or none (ADR 0073 § 9). The quote is
-- kept: the note still says what it is about once its file is gone.
CREATE TABLE book_notes (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    book_id    BLOB    NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    file_id    BLOB    REFERENCES media_files (id) ON DELETE SET NULL,
    place      INTEGER NOT NULL CHECK (place >= 0),
    offset_at  INTEGER NOT NULL CHECK (offset_at >= 0),
    length     INTEGER NOT NULL CHECK (length > 0),
    percent    REAL    NOT NULL CHECK (percent BETWEEN 0 AND 1),
    color      TEXT    NOT NULL CHECK (color IN ('yellow', 'green', 'blue', 'pink')),
    quote      TEXT    NOT NULL,
    note       TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX book_notes_of ON book_notes (account_id, book_id);

-- Time spent reading, a day at a time: the day is that of the reader's own clock.
CREATE TABLE book_time (
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    day        TEXT    NOT NULL CHECK (length(day) = 10),
    book_id    BLOB    NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    seconds    INTEGER NOT NULL CHECK (seconds BETWEEN 0 AND 86400),
    PRIMARY KEY (account_id, day, book_id)
) STRICT, WITHOUT ROWID;

-- Minutes a day one means to read; no line, no goal.
CREATE TABLE book_goals (
    account_id BLOB    PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    minutes    INTEGER NOT NULL CHECK (minutes BETWEEN 1 AND 600)
) STRICT;

-- +goose Down
DROP TABLE book_goals;
DROP TABLE book_time;
DROP TABLE book_notes;
