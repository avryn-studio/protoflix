-- +goose Up

-- Quality control (ADR 0072): what was checked of each file, and what was found.
-- Nothing here is ever written in a library. A file whose size or date changed is
-- checked again.
CREATE TABLE quality_files (
    file_id         BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    -- What the analysis says (labels, a file that cannot be opened): the
    -- version of these rules, and when they were applied.
    facts_version   INTEGER NOT NULL DEFAULT 0,
    facts_at        INTEGER NOT NULL DEFAULT 0,
    -- Excerpts of the file: the version of the checks, and the file they read.
    samples_version INTEGER NOT NULL DEFAULT 0,
    samples_at      INTEGER,
    samples_size    INTEGER NOT NULL DEFAULT 0,
    samples_mtime   INTEGER NOT NULL DEFAULT 0,
    -- The whole file, read when the administrator asks.
    read_asked_at   INTEGER,
    read_job        TEXT    NOT NULL DEFAULT '', -- that reads it, while it was asked for
    read_at         INTEGER,
    read_size       INTEGER NOT NULL DEFAULT 0,
    read_mtime      INTEGER NOT NULL DEFAULT 0,
    read_errors     INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;
CREATE INDEX quality_files_asked ON quality_files (read_asked_at) WHERE read_asked_at IS NOT NULL;

CREATE TABLE quality_findings (
    id         BLOB    PRIMARY KEY CHECK (length(id) = 16),
    file_id    BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (kind IN ('unreadable', 'truncated', 'damaged', 'definition', 'audio_offset', 'track_language', 'default_track', 'duplicate')),
    -- What it is about in the file: a track, or the title of a duplicate.
    subject    TEXT    NOT NULL DEFAULT '',
    certainty  TEXT    NOT NULL CHECK (certainty IN ('certain', 'suspected')),
    evidence   TEXT    NOT NULL CHECK (json_valid(evidence)),
    -- What was looked at: while it is the same, an ignored finding stays so.
    signature  TEXT    NOT NULL,
    found_at   INTEGER NOT NULL,
    ignored_at INTEGER,
    UNIQUE (file_id, kind, subject)
) STRICT;
CREATE INDEX quality_findings_kind ON quality_findings (kind, found_at DESC);

-- +goose Down
DROP TABLE quality_findings;
DROP TABLE quality_files;
