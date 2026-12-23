-- +goose Up

-- Notes put in a translation (ADR 0076): book_notes only knows the files of the libraries,
-- and says none for these. A note outlives its translation, as it outlives a file.
CREATE TABLE book_translation_notes (
    note_id        BLOB PRIMARY KEY REFERENCES book_notes (id) ON DELETE CASCADE,
    translation_id BLOB NOT NULL REFERENCES book_translations (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX book_translation_notes_of ON book_translation_notes (translation_id);

-- +goose Down
DROP TABLE book_translation_notes;
