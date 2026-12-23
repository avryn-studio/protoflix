-- +goose NO TRANSACTION
-- ADR 0073: libraries of books, read in ProtoFlix. The table of libraries is rebuilt to
-- accept the kind, as SQLite prescribes (see 00029): foreign keys off, or its DROP would
-- run every ON DELETE CASCADE.

-- +goose Up
PRAGMA foreign_keys = OFF;

BEGIN IMMEDIATE;

CREATE TABLE libraries_new (
    id               BLOB    PRIMARY KEY CHECK (length(id) = 16),
    name             TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    kind             TEXT    NOT NULL CHECK (kind IN ('movies', 'series', 'music', 'personal', 'private', 'books')),
    owner_account_id BLOB    REFERENCES accounts (id) ON DELETE CASCADE,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    accepts_downloads INTEGER NOT NULL DEFAULT 0 CHECK (accepts_downloads IN (0, 1)),
    previews_enabled INTEGER NOT NULL DEFAULT 0 CHECK (previews_enabled IN (0, 1)),
    CHECK ((kind = 'private') = (owner_account_id IS NOT NULL))
) STRICT;
INSERT INTO libraries_new (id, name, kind, owner_account_id, created_at, updated_at, accepts_downloads, previews_enabled)
SELECT id, name, kind, owner_account_id, created_at, updated_at, accepts_downloads, previews_enabled FROM libraries;
DROP TABLE libraries;
ALTER TABLE libraries_new RENAME TO libraries;
CREATE UNIQUE INDEX libraries_name ON libraries (lower(name)) WHERE owner_account_id IS NULL;
CREATE UNIQUE INDEX libraries_private_owner ON libraries (owner_account_id) WHERE owner_account_id IS NOT NULL;

-- A book: a work, whatever the number of its files (an EPUB and a PDF of the same one).
-- Never deleted because its files went: it comes back with them, and so does where one was.
CREATE TABLE books (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    library_id   BLOB    NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    -- What groups files, read from them: never changed by a correction.
    match_key    TEXT    NOT NULL,
    -- How good what the files say is: 0 the file's name, 1 a PDF, 2 an EPUB or an OPF.
    meta_rank    INTEGER NOT NULL DEFAULT 0,
    title        TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    sort_title   TEXT    NOT NULL,
    author_sort  TEXT    NOT NULL DEFAULT '',
    series       TEXT    NOT NULL DEFAULT '',
    series_key   TEXT    NOT NULL DEFAULT '',
    series_index REAL,
    language     TEXT    NOT NULL DEFAULT '',
    publisher    TEXT    NOT NULL DEFAULT '',
    published    TEXT    NOT NULL DEFAULT '', -- YYYY, YYYY-MM or YYYY-MM-DD
    isbn         TEXT    NOT NULL DEFAULT '',
    synopsis     TEXT    NOT NULL DEFAULT '',
    subjects     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(subjects) AND json_type(subjects) = 'array'),
    -- Minimum age (0 = all audiences); NULL = unknown, hidden under an age limit.
    age_min      INTEGER CHECK (age_min IS NULL OR age_min IN (0, 10, 12, 16, 18)),
    -- Title, authors, series and ISBN, without accents nor capitals.
    search_text  TEXT    NOT NULL DEFAULT '',
    -- Fields corrected by hand: a scan leaves them alone.
    locked       TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(locked) AND json_type(locked) = 'array'),
    added_at     INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    UNIQUE (library_id, match_key)
) STRICT;
CREATE INDEX books_title ON books (sort_title, id);
CREATE INDEX books_added ON books (added_at DESC, id);
CREATE INDEX books_series ON books (series_key, series_index) WHERE series_key <> '';

CREATE TABLE book_authors (
    book_id    BLOB    NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL,
    name       TEXT    NOT NULL,
    sort_name  TEXT    NOT NULL,
    author_key TEXT    NOT NULL,
    PRIMARY KEY (book_id, position)
) STRICT, WITHOUT ROWID;
CREATE INDEX book_authors_key ON book_authors (author_key, book_id);

CREATE TABLE book_files (
    file_id        BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    book_id        BLOB    REFERENCES books (id) ON DELETE SET NULL,
    format         TEXT    NOT NULL CHECK (format IN ('epub', 'pdf')),
    -- protected: locked by its seller, never opened.
    state          TEXT    NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'ready', 'protected', 'unreadable')),
    problem        TEXT    NOT NULL DEFAULT '',
    pages          INTEGER NOT NULL DEFAULT 0, -- of a PDF; an EPUB counts chapters
    -- An EPUB's chapters' lengths and table of contents.
    outline        TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(outline)),
    -- When a cover was found in the file or beside it.
    cover_at       INTEGER,
    parser_version INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX book_files_book ON book_files (book_id);

-- A cover chosen by hand, or the first page of a PDF as a browser drew it.
CREATE TABLE book_covers (
    book_id    BLOB    PRIMARY KEY REFERENCES books (id) ON DELETE CASCADE,
    source     TEXT    NOT NULL CHECK (source IN ('manual', 'page')),
    image      BLOB    NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE book_progress (
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    book_id    BLOB    NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    file_id    BLOB    REFERENCES media_files (id) ON DELETE SET NULL,
    place      INTEGER NOT NULL CHECK (place >= 0),   -- chapter, or page, from 0
    offset_at  INTEGER NOT NULL DEFAULT 0 CHECK (offset_at >= 0), -- in the chapter's text
    percent    REAL    NOT NULL CHECK (percent BETWEEN 0 AND 1),
    finished   INTEGER NOT NULL DEFAULT 0 CHECK (finished IN (0, 1)),
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (account_id, book_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX book_progress_recent ON book_progress (account_id, updated_at DESC);

CREATE TABLE book_bookmarks (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    account_id BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    book_id    BLOB    NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    file_id    BLOB    REFERENCES media_files (id) ON DELETE SET NULL,
    place      INTEGER NOT NULL CHECK (place >= 0),
    offset_at  INTEGER NOT NULL DEFAULT 0 CHECK (offset_at >= 0),
    percent    REAL    NOT NULL CHECK (percent BETWEEN 0 AND 1),
    label      TEXT    NOT NULL DEFAULT '' CHECK (length(label) <= 300),
    created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX book_bookmarks_of ON book_bookmarks (account_id, book_id);

-- Any line here fails the commit: nothing may point to a lost row.
CREATE TEMP TABLE books_fk_check (n INTEGER NOT NULL CHECK (n = 0));
INSERT INTO books_fk_check SELECT count(*) FROM pragma_foreign_key_check;
DROP TABLE books_fk_check;

COMMIT;

PRAGMA foreign_keys = ON;

-- +goose Down
-- Libraries of books go, with what is known of them; the files on the disks stay.
DELETE FROM libraries WHERE kind = 'books';
UPDATE media_files SET identify_state = 'unrecognized' WHERE id IN (SELECT file_id FROM book_files);

PRAGMA foreign_keys = OFF;

BEGIN IMMEDIATE;

DROP TABLE book_bookmarks;
DROP TABLE book_progress;
DROP TABLE book_covers;
DROP TABLE book_files;
DROP TABLE book_authors;
DROP TABLE books;

CREATE TABLE libraries_old (
    id               BLOB    PRIMARY KEY CHECK (length(id) = 16),
    name             TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    kind             TEXT    NOT NULL CHECK (kind IN ('movies', 'series', 'music', 'personal', 'private')),
    owner_account_id BLOB    REFERENCES accounts (id) ON DELETE CASCADE,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    accepts_downloads INTEGER NOT NULL DEFAULT 0 CHECK (accepts_downloads IN (0, 1)),
    previews_enabled INTEGER NOT NULL DEFAULT 0 CHECK (previews_enabled IN (0, 1)),
    CHECK ((kind = 'private') = (owner_account_id IS NOT NULL))
) STRICT;
INSERT INTO libraries_old (id, name, kind, owner_account_id, created_at, updated_at, accepts_downloads, previews_enabled)
SELECT id, name, kind, owner_account_id, created_at, updated_at, accepts_downloads, previews_enabled FROM libraries;
DROP TABLE libraries;
ALTER TABLE libraries_old RENAME TO libraries;
CREATE UNIQUE INDEX libraries_name ON libraries (lower(name)) WHERE owner_account_id IS NULL;
CREATE UNIQUE INDEX libraries_private_owner ON libraries (owner_account_id) WHERE owner_account_id IS NOT NULL;

COMMIT;

PRAGMA foreign_keys = ON;
