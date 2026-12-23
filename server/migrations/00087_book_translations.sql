-- +goose Up
-- ADR 0076: books translated by a model. The original is never touched: a translation is
-- an EPUB of its own, in DATA_DIR/books/translations, that only these rows know of.
CREATE TABLE book_translations (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    book_id      BLOB    NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    file_id      BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    -- The file as it was when its passages were read.
    source_size  INTEGER NOT NULL,
    source_mtime INTEGER NOT NULL,
    language     TEXT    NOT NULL CHECK (length(language) = 3),
    status       TEXT    NOT NULL CHECK (status IN ('ready', 'translating', 'stopped', 'failed', 'done')),
    code         TEXT    NOT NULL DEFAULT '',
    -- The run under way: a job left over from another does nothing.
    run          TEXT    NOT NULL DEFAULT '',
    job          TEXT    NOT NULL DEFAULT '',
    passages     INTEGER NOT NULL DEFAULT 0,
    letters      INTEGER NOT NULL DEFAULT 0,
    kept         INTEGER NOT NULL DEFAULT 0, -- left in the original's language
    -- Tokens, estimated for what remained at the agreement, then used in all.
    estimate_in  INTEGER NOT NULL DEFAULT 0,
    estimate_out INTEGER NOT NULL DEFAULT 0,
    used_in      INTEGER NOT NULL DEFAULT 0,
    used_out     INTEGER NOT NULL DEFAULT 0,
    usd          REAL,
    -- The run stops, and asks again, once this many tokens are used.
    ceiling      INTEGER NOT NULL DEFAULT 0,
    -- Where the text went, as the administrator agreed.
    destination  TEXT    NOT NULL DEFAULT '',
    host         TEXT    NOT NULL DEFAULT '',
    model        TEXT    NOT NULL DEFAULT '',
    glossary     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(glossary)),
    outline      TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(outline)),
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    -- A PDF whose pages a model looks at, and how many of them are pictures.
    pictures     INTEGER NOT NULL DEFAULT 0 CHECK (pictures IN (0, 1)),
    pages        INTEGER NOT NULL DEFAULT 0,
    -- Its text comes from under scanned pages, where a machine had put it.
    scan         INTEGER NOT NULL DEFAULT 0 CHECK (scan IN (0, 1)),
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    UNIQUE (file_id, language)
) STRICT;
CREATE INDEX book_translations_book ON book_translations (book_id);

-- Passages already translated, by the hash of their source: kept until the book is
-- written, so that nothing is paid for twice.
CREATE TABLE book_translation_passages (
    translation_id BLOB NOT NULL REFERENCES book_translations (id) ON DELETE CASCADE,
    passage        BLOB NOT NULL CHECK (length(passage) = 16),
    text           TEXT NOT NULL,
    PRIMARY KEY (translation_id, passage)
) STRICT, WITHOUT ROWID;

-- Scanned pages, as a model read them: of the file, so that a second language does not
-- have them read again.
CREATE TABLE book_page_texts (
    file_id      BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    page         INTEGER NOT NULL CHECK (page >= 0),
    source_size  INTEGER NOT NULL,
    source_mtime INTEGER NOT NULL,
    content      TEXT    NOT NULL CHECK (json_valid(content)),
    PRIMARY KEY (file_id, page)
) STRICT, WITHOUT ROWID;

-- Places in a translation: book_progress and book_bookmarks only know the files of the
-- libraries, and say none for these.
CREATE TABLE book_translation_progress (
    account_id     BLOB NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    book_id        BLOB NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    translation_id BLOB NOT NULL REFERENCES book_translations (id) ON DELETE CASCADE,
    PRIMARY KEY (account_id, book_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX book_translation_progress_of ON book_translation_progress (translation_id);

CREATE TABLE book_translation_bookmarks (
    bookmark_id    BLOB PRIMARY KEY REFERENCES book_bookmarks (id) ON DELETE CASCADE,
    translation_id BLOB NOT NULL REFERENCES book_translations (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX book_translation_bookmarks_of ON book_translation_bookmarks (translation_id);

-- +goose Down
DROP TABLE book_translation_bookmarks;
DROP TABLE book_translation_progress;
DROP TABLE book_page_texts;
DROP TABLE book_translation_passages;
DROP TABLE book_translations;
