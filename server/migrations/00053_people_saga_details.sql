-- +goose Up

-- What a person's page tells beyond the works (revue V1, 2.7), asked of the
-- provider the first time the page is opened. Dates are YYYY-MM-DD, '' when
-- unknown. details_at: when asked, NULL never.
ALTER TABLE people ADD COLUMN biography  TEXT NOT NULL DEFAULT '';
ALTER TABLE people ADD COLUMN birthday   TEXT NOT NULL DEFAULT '';
ALTER TABLE people ADD COLUMN deathday   TEXT NOT NULL DEFAULT '';
ALTER TABLE people ADD COLUMN birthplace TEXT NOT NULL DEFAULT '';
ALTER TABLE people ADD COLUMN details_at INTEGER;

-- Search finds people by their name (2.6), accents ignored like the works.
CREATE VIRTUAL TABLE people_words USING fts5(
    person_id UNINDEXED, name,
    tokenize = 'unicode61 remove_diacritics 2'
);
INSERT INTO people_words (person_id, name) SELECT id, name FROM people;
-- +goose StatementBegin
CREATE TRIGGER people_words_insert AFTER INSERT ON people
BEGIN
    INSERT INTO people_words (person_id, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER people_words_rename AFTER UPDATE OF name ON people
WHEN NEW.name <> OLD.name
BEGIN
    DELETE FROM people_words WHERE person_id = OLD.id;
    INSERT INTO people_words (person_id, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER people_words_delete AFTER DELETE ON people
BEGIN
    DELETE FROM people_words WHERE person_id = OLD.id;
END;
-- +goose StatementEnd

-- A saga's works as the provider lists them, held here or not (2.8), asked
-- the first time its page is opened. parts_at: when asked, NULL never.
ALTER TABLE collections ADD COLUMN parts_at INTEGER;
CREATE TABLE collection_parts (
    collection_id BLOB    NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    external_id   TEXT    NOT NULL,
    title         TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    year          INTEGER,
    poster_path   TEXT    NOT NULL DEFAULT '',
    position      INTEGER NOT NULL,
    PRIMARY KEY (collection_id, external_id)
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE collection_parts;
ALTER TABLE collections DROP COLUMN parts_at;
DROP TRIGGER people_words_delete;
DROP TRIGGER people_words_rename;
DROP TRIGGER people_words_insert;
DROP TABLE people_words;
ALTER TABLE people DROP COLUMN details_at;
ALTER TABLE people DROP COLUMN birthplace;
ALTER TABLE people DROP COLUMN deathday;
ALTER TABLE people DROP COLUMN birthday;
ALTER TABLE people DROP COLUMN biography;
