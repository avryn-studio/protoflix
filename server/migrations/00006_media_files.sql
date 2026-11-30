-- +goose Up

-- A physical file found in a library source (ADR 0014). Its identity is the
-- id, not the path: a rename or move keeps the row (and, later, its links
-- to catalogue items, playback progress and history).
CREATE TABLE media_files (
    id                BLOB    PRIMARY KEY CHECK (length(id) = 16),
    source_id         BLOB    NOT NULL REFERENCES library_sources (id) ON DELETE CASCADE,
    rel_path          TEXT    NOT NULL CHECK (length(rel_path) BETWEEN 1 AND 4096),
    size_bytes        INTEGER NOT NULL CHECK (size_bytes >= 0),
    mtime             INTEGER NOT NULL,
    quick_fingerprint BLOB    CHECK (quick_fingerprint IS NULL OR length(quick_fingerprint) = 32),
    -- present: seen by the last scan; settling: new or changing, waiting to
    -- be stable; missing: not seen while its source was online (not yet
    -- confirmed); deleted: missing confirmed over time and scans.
    presence          TEXT    NOT NULL CHECK (presence IN ('present', 'settling', 'missing', 'deleted')),
    presence_since    INTEGER NOT NULL,
    missed_scans      INTEGER NOT NULL DEFAULT 0 CHECK (missed_scans >= 0),
    first_seen_at     INTEGER NOT NULL,
    last_seen_at      INTEGER NOT NULL,
    analysis_version  INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
) STRICT;
-- One live row per path in a source; deleted rows keep their history.
CREATE UNIQUE INDEX media_files_path ON media_files (source_id, rel_path) WHERE presence <> 'deleted';
CREATE INDEX media_files_presence ON media_files (source_id, presence);
-- Move detection: same size (and fingerprint) among missing files.
CREATE INDEX media_files_size ON media_files (size_bytes) WHERE presence = 'missing';

-- One scan of one source: progress, counters and outcome (admin view).
CREATE TABLE scan_runs (
    id            BLOB    PRIMARY KEY CHECK (length(id) = 16),
    source_id     BLOB    NOT NULL REFERENCES library_sources (id) ON DELETE CASCADE,
    kind          TEXT    NOT NULL CHECK (kind IN ('full', 'incremental')),
    state         TEXT    NOT NULL CHECK (state IN ('running', 'completed', 'aborted')),
    abort_reason  TEXT    NOT NULL DEFAULT '',
    files_seen    INTEGER NOT NULL DEFAULT 0,
    files_new     INTEGER NOT NULL DEFAULT 0,
    files_changed INTEGER NOT NULL DEFAULT 0,
    files_moved   INTEGER NOT NULL DEFAULT 0,
    files_missing INTEGER NOT NULL DEFAULT 0,
    files_deleted INTEGER NOT NULL DEFAULT 0,
    files_settling INTEGER NOT NULL DEFAULT 0,
    errors        INTEGER NOT NULL DEFAULT 0,
    started_at    INTEGER NOT NULL,
    finished_at   INTEGER
) STRICT;
CREATE INDEX scan_runs_source ON scan_runs (source_id, started_at DESC);

-- +goose Down
DROP TABLE scan_runs;
DROP TABLE media_files;
