-- +goose Up

-- The full-text tables of the search are reached by a work's number (their
-- rowid), not by its id: item_id is an unindexed column of FTS5, and every
-- "delete the entry of this work" read the whole index. With 50,000 works,
-- identifying them cost about half an hour of the writer on a PC, more on a
-- small board (audit V1, zone 13.1). search_keys gives each work a number
-- that VACUUM keeps (an INTEGER PRIMARY KEY).
CREATE TABLE search_keys (
    rid     INTEGER PRIMARY KEY,
    item_id BLOB    NOT NULL UNIQUE
);
INSERT INTO search_keys (item_id)
SELECT item_id FROM search_words UNION SELECT item_id FROM search_trigrams;

-- The entries already there take their work's number: kept aside, emptied,
-- written back (one per work).
CREATE TABLE search_words_kept AS
SELECT item_id, title, original_title, genres, credits FROM search_words GROUP BY item_id;
CREATE TABLE search_trigrams_kept AS
SELECT item_id, titles FROM search_trigrams GROUP BY item_id;
DELETE FROM search_words;
DELETE FROM search_trigrams;
INSERT INTO search_words (rowid, item_id, title, original_title, genres, credits)
SELECT k.rid, w.item_id, w.title, w.original_title, w.genres, w.credits
FROM search_words_kept w JOIN search_keys k ON k.item_id = w.item_id;
INSERT INTO search_trigrams (rowid, item_id, titles)
SELECT k.rid, t.item_id, t.titles
FROM search_trigrams_kept t JOIN search_keys k ON k.item_id = t.item_id;
DROP TABLE search_words_kept;
DROP TABLE search_trigrams_kept;

-- +goose Down
DROP TABLE search_keys;
