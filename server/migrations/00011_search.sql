-- +goose Up

-- Full-text search (ADR 0015), fed by the application whenever the shown
-- metadata of a top-level item changes. Words: accents and case ignored,
-- prefixes; trigrams: any part of a title ("xpan" finds The Expanse).
CREATE VIRTUAL TABLE search_words USING fts5(
    item_id UNINDEXED, title, original_title, genres,
    tokenize = 'unicode61 remove_diacritics 2'
);
CREATE VIRTUAL TABLE search_trigrams USING fts5(
    item_id UNINDEXED, titles,
    tokenize = 'trigram remove_diacritics 1'
);

-- Backfill the items that already exist.
INSERT INTO search_words (item_id, title, original_title, genres)
SELECT id, title, original_title, (SELECT group_concat(value, ' ') FROM json_each(genres))
FROM media_items WHERE parent_id IS NULL;
INSERT INTO search_trigrams (item_id, titles)
SELECT id, title || ' ' || original_title FROM media_items WHERE parent_id IS NULL;

-- Manual corrections are locked values (ADR 0014).
CREATE INDEX metadata_values_manual ON metadata_values (item_id) WHERE source = 'manual';

-- +goose Down
DROP INDEX metadata_values_manual;
DROP TABLE search_trigrams;
DROP TABLE search_words;
