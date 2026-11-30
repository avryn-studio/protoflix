-- +goose Up

-- The recap joins what can be skipped. The kinds are a CHECK, so the table is
-- rebuilt. Files are checked again once, as their subtitles were never read;
-- nothing else refers to these tables.
CREATE TABLE media_markers_new (
    file_id  BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    kind     TEXT    NOT NULL CHECK (kind IN ('intro', 'credits', 'recap')),
    start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
    end_ms   INTEGER NOT NULL,
    PRIMARY KEY (file_id, kind),
    CHECK (end_ms > start_ms)
) STRICT, WITHOUT ROWID;
INSERT INTO media_markers_new SELECT file_id, kind, start_ms, end_ms FROM media_markers;
DROP TABLE media_markers;
ALTER TABLE media_markers_new RENAME TO media_markers;
DELETE FROM media_marker_checks;

-- +goose Down
DELETE FROM media_markers WHERE kind = 'recap';
CREATE TABLE media_markers_old (
    file_id  BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    kind     TEXT    NOT NULL CHECK (kind IN ('intro', 'credits')),
    start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
    end_ms   INTEGER NOT NULL,
    PRIMARY KEY (file_id, kind),
    CHECK (end_ms > start_ms)
) STRICT, WITHOUT ROWID;
INSERT INTO media_markers_old SELECT file_id, kind, start_ms, end_ms FROM media_markers;
DROP TABLE media_markers;
ALTER TABLE media_markers_old RENAME TO media_markers;
