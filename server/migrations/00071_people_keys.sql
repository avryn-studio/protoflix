-- +goose Up

-- The full-text tables of people are reached by a person's number (their rowid),
-- as the works' are since 00058 (audit V1, zone 13.1): person_id is an unindexed
-- column of FTS5, and every rename or removal of a person read both indexes whole.
-- Forgetting the people no work refers to any more (after each identification)
-- cost a pass over the index per person. people_keys gives each person a number
-- that VACUUM keeps (an INTEGER PRIMARY KEY).
CREATE TABLE people_keys (
    rid       INTEGER PRIMARY KEY,
    person_id BLOB    NOT NULL UNIQUE
);
INSERT INTO people_keys (person_id) SELECT id FROM people;

-- The entries take their person's number: emptied, written back from people.
DELETE FROM people_words;
DELETE FROM people_trigrams;
INSERT INTO people_words (rowid, person_id, name)
SELECT k.rid, p.id, p.name FROM people p JOIN people_keys k ON k.person_id = p.id;
INSERT INTO people_trigrams (rowid, person_id, name)
SELECT k.rid, p.id, p.name FROM people p JOIN people_keys k ON k.person_id = p.id;

DROP TRIGGER people_words_insert;
DROP TRIGGER people_words_rename;
DROP TRIGGER people_words_delete;
DROP TRIGGER people_trigrams_insert;
DROP TRIGGER people_trigrams_rename;
DROP TRIGGER people_trigrams_delete;

-- +goose StatementBegin
CREATE TRIGGER people_index_insert AFTER INSERT ON people
BEGIN
    INSERT OR IGNORE INTO people_keys (person_id) VALUES (NEW.id);
    INSERT INTO people_words (rowid, person_id, name)
    VALUES ((SELECT rid FROM people_keys WHERE person_id = NEW.id), NEW.id, NEW.name);
    INSERT INTO people_trigrams (rowid, person_id, name)
    VALUES ((SELECT rid FROM people_keys WHERE person_id = NEW.id), NEW.id, NEW.name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER people_index_rename AFTER UPDATE OF name ON people
WHEN NEW.name <> OLD.name
BEGIN
    DELETE FROM people_words WHERE rowid = (SELECT rid FROM people_keys WHERE person_id = OLD.id);
    DELETE FROM people_trigrams WHERE rowid = (SELECT rid FROM people_keys WHERE person_id = OLD.id);
    INSERT INTO people_words (rowid, person_id, name)
    VALUES ((SELECT rid FROM people_keys WHERE person_id = NEW.id), NEW.id, NEW.name);
    INSERT INTO people_trigrams (rowid, person_id, name)
    VALUES ((SELECT rid FROM people_keys WHERE person_id = NEW.id), NEW.id, NEW.name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER people_index_delete AFTER DELETE ON people
BEGIN
    DELETE FROM people_words WHERE rowid = (SELECT rid FROM people_keys WHERE person_id = OLD.id);
    DELETE FROM people_trigrams WHERE rowid = (SELECT rid FROM people_keys WHERE person_id = OLD.id);
    DELETE FROM people_keys WHERE person_id = OLD.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER people_index_delete;
DROP TRIGGER people_index_rename;
DROP TRIGGER people_index_insert;
DROP TABLE people_keys;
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
