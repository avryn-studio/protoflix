-- +goose Up

-- Parts of a file a viewer may want to skip, found by comparing the episodes of
-- a season. Checked files are remembered, with or without a result.
CREATE TABLE media_markers (
    file_id  BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    kind     TEXT    NOT NULL CHECK (kind IN ('intro', 'credits')),
    start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
    end_ms   INTEGER NOT NULL,
    PRIMARY KEY (file_id, kind),
    CHECK (end_ms > start_ms)
) STRICT, WITHOUT ROWID;

CREATE TABLE media_marker_checks (
    file_id    BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    size_bytes INTEGER NOT NULL,
    mtime      INTEGER NOT NULL,
    checked_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE media_marker_checks;
DROP TABLE media_markers;
