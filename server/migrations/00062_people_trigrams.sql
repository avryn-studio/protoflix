-- +goose Up

-- Search finds a person by a fragment of their name too (V2, catalogue):
-- « ohans » finds Scarlett Johansson, as « xpans » finds The Expanse.
-- Accents and case ignored, kept in step with people like people_words.
CREATE VIRTUAL TABLE people_trigrams USING fts5(
    person_id UNINDEXED, name,
    tokenize = 'trigram remove_diacritics 1'
);
INSERT INTO people_trigrams (person_id, name) SELECT id, name FROM people;
-- +goose StatementBegin
CREATE TRIGGER people_trigrams_insert AFTER INSERT ON people
BEGIN
    INSERT INTO people_trigrams (person_id, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER people_trigrams_rename AFTER UPDATE OF name ON people
WHEN NEW.name <> OLD.name
BEGIN
    DELETE FROM people_trigrams WHERE person_id = OLD.id;
    INSERT INTO people_trigrams (person_id, name) VALUES (NEW.id, NEW.name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER people_trigrams_delete AFTER DELETE ON people
BEGIN
    DELETE FROM people_trigrams WHERE person_id = OLD.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER people_trigrams_delete;
DROP TRIGGER people_trigrams_rename;
DROP TRIGGER people_trigrams_insert;
DROP TABLE people_trigrams;
