-- +goose Up

-- Music search by any part of a title or a name (audit V1, 13.1): a trigram
-- index instead of LIKE '%…%' over every track. It holds the sort keys the
-- search already compared (lower case, no accents), kept in step by triggers.
-- Its rows share the rowid of their item, so that a trigger finds its row at
-- once (a library of 48 000 tracks removed would otherwise scan the index for
-- each one); the search itself goes by item_id. A migration that rebuilds
-- media_items or music_artists must fill these two tables again.
CREATE VIRTUAL TABLE music_track_trigrams USING fts5(
    item_id UNINDEXED, sort_title,
    tokenize = 'trigram'
);
INSERT INTO music_track_trigrams (rowid, item_id, sort_title)
SELECT rowid, id, sort_title FROM media_items WHERE kind = 'track';
-- +goose StatementBegin
CREATE TRIGGER music_track_trigrams_insert AFTER INSERT ON media_items
WHEN NEW.kind = 'track'
BEGIN
    INSERT INTO music_track_trigrams (rowid, item_id, sort_title) VALUES (NEW.rowid, NEW.id, NEW.sort_title);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER music_track_trigrams_retitle AFTER UPDATE OF sort_title ON media_items
WHEN NEW.kind = 'track' AND NEW.sort_title IS NOT OLD.sort_title
BEGIN
    DELETE FROM music_track_trigrams WHERE rowid = OLD.rowid;
    INSERT INTO music_track_trigrams (rowid, item_id, sort_title) VALUES (NEW.rowid, NEW.id, NEW.sort_title);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER music_track_trigrams_delete AFTER DELETE ON media_items
WHEN OLD.kind = 'track'
BEGIN
    DELETE FROM music_track_trigrams WHERE rowid = OLD.rowid;
END;
-- +goose StatementEnd

CREATE VIRTUAL TABLE music_album_trigrams USING fts5(
    item_id UNINDEXED, sort_title,
    tokenize = 'trigram'
);
INSERT INTO music_album_trigrams (rowid, item_id, sort_title)
SELECT rowid, id, sort_title FROM media_items WHERE kind = 'album';
-- +goose StatementBegin
CREATE TRIGGER music_album_trigrams_insert AFTER INSERT ON media_items
WHEN NEW.kind = 'album'
BEGIN
    INSERT INTO music_album_trigrams (rowid, item_id, sort_title) VALUES (NEW.rowid, NEW.id, NEW.sort_title);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER music_album_trigrams_retitle AFTER UPDATE OF sort_title ON media_items
WHEN NEW.kind = 'album' AND NEW.sort_title IS NOT OLD.sort_title
BEGIN
    DELETE FROM music_album_trigrams WHERE rowid = OLD.rowid;
    INSERT INTO music_album_trigrams (rowid, item_id, sort_title) VALUES (NEW.rowid, NEW.id, NEW.sort_title);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER music_album_trigrams_delete AFTER DELETE ON media_items
WHEN OLD.kind = 'album'
BEGIN
    DELETE FROM music_album_trigrams WHERE rowid = OLD.rowid;
END;
-- +goose StatementEnd

-- A common text is found by reading the tracks in title order, up to a page.
CREATE INDEX media_items_track_title ON media_items (sort_title, id) WHERE kind = 'track';

CREATE VIRTUAL TABLE music_artist_trigrams USING fts5(
    artist_id UNINDEXED, sort_name,
    tokenize = 'trigram'
);
INSERT INTO music_artist_trigrams (rowid, artist_id, sort_name) SELECT rowid, id, sort_name FROM music_artists;
-- +goose StatementBegin
CREATE TRIGGER music_artist_trigrams_insert AFTER INSERT ON music_artists
BEGIN
    INSERT INTO music_artist_trigrams (rowid, artist_id, sort_name) VALUES (NEW.rowid, NEW.id, NEW.sort_name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER music_artist_trigrams_rename AFTER UPDATE OF sort_name ON music_artists
WHEN NEW.sort_name IS NOT OLD.sort_name
BEGIN
    DELETE FROM music_artist_trigrams WHERE rowid = OLD.rowid;
    INSERT INTO music_artist_trigrams (rowid, artist_id, sort_name) VALUES (NEW.rowid, NEW.id, NEW.sort_name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER music_artist_trigrams_delete AFTER DELETE ON music_artists
BEGIN
    DELETE FROM music_artist_trigrams WHERE rowid = OLD.rowid;
END;
-- +goose StatementEnd

-- +goose Down
DROP INDEX media_items_track_title;
DROP TRIGGER music_artist_trigrams_delete;
DROP TRIGGER music_artist_trigrams_rename;
DROP TRIGGER music_artist_trigrams_insert;
DROP TABLE music_artist_trigrams;
DROP TRIGGER music_album_trigrams_delete;
DROP TRIGGER music_album_trigrams_retitle;
DROP TRIGGER music_album_trigrams_insert;
DROP TABLE music_album_trigrams;
DROP TRIGGER music_track_trigrams_delete;
DROP TRIGGER music_track_trigrams_retitle;
DROP TRIGGER music_track_trigrams_insert;
DROP TABLE music_track_trigrams;
