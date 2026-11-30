-- +goose Up

-- Technical analysis of a media file (lot 2c, ADR 0010). One row per
-- analysed file; media_files.analysis_version records which parser version
-- produced it (0: to analyse, reset by the scanner when the content changes).
CREATE TABLE media_analyses (
    file_id        BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    -- ok: analysed; unreadable: the engine could not parse the file (corrupt,
    -- truncated, not media). Retried only when the file or the parser changes.
    status         TEXT    NOT NULL CHECK (status IN ('ok', 'unreadable')),
    error          TEXT    NOT NULL DEFAULT '',
    container      TEXT    NOT NULL DEFAULT '',
    duration_ms    INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    bit_rate       INTEGER NOT NULL DEFAULT 0 CHECK (bit_rate >= 0),
    parser_version INTEGER NOT NULL,
    engine         TEXT    NOT NULL DEFAULT '',
    analyzed_at    INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Streams as found; empty text and 0 mean "not reported", never a guess.
CREATE TABLE media_streams (
    file_id          BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    stream_index     INTEGER NOT NULL CHECK (stream_index >= 0),
    kind             TEXT    NOT NULL CHECK (kind IN ('video', 'audio', 'subtitle', 'data', 'attachment')),
    codec            TEXT    NOT NULL DEFAULT '',
    profile          TEXT    NOT NULL DEFAULT '',
    level            INTEGER NOT NULL DEFAULT 0,
    bit_rate         INTEGER NOT NULL DEFAULT 0,
    width            INTEGER NOT NULL DEFAULT 0,
    height           INTEGER NOT NULL DEFAULT 0,
    frame_rate       TEXT    NOT NULL DEFAULT '',
    bit_depth        INTEGER NOT NULL DEFAULT 0,
    pix_fmt          TEXT    NOT NULL DEFAULT '',
    color_primaries  TEXT    NOT NULL DEFAULT '',
    color_transfer   TEXT    NOT NULL DEFAULT '',
    color_space      TEXT    NOT NULL DEFAULT '',
    color_range      TEXT    NOT NULL DEFAULT '',
    hdr              TEXT    NOT NULL DEFAULT '' CHECK (hdr IN ('', 'none', 'hdr10', 'hlg', 'dolby_vision')),
    dv_profile       INTEGER NOT NULL DEFAULT 0,
    channels         INTEGER NOT NULL DEFAULT 0,
    channel_layout   TEXT    NOT NULL DEFAULT '',
    sample_rate      INTEGER NOT NULL DEFAULT 0,
    language         TEXT    NOT NULL DEFAULT '',
    title            TEXT    NOT NULL DEFAULT '',
    is_default       INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
    is_forced        INTEGER NOT NULL DEFAULT 0 CHECK (is_forced IN (0, 1)),
    hearing_impaired INTEGER NOT NULL DEFAULT 0 CHECK (hearing_impaired IN (0, 1)),
    subtitle_format  TEXT    NOT NULL DEFAULT '' CHECK (subtitle_format IN ('', 'text', 'bitmap')),
    PRIMARY KEY (file_id, stream_index)
) STRICT, WITHOUT ROWID;

CREATE TABLE media_chapters (
    file_id  BLOB    NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position >= 0),
    start_ms INTEGER NOT NULL CHECK (start_ms >= 0),
    end_ms   INTEGER NOT NULL CHECK (end_ms >= 0),
    title    TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (file_id, position)
) STRICT, WITHOUT ROWID;

-- Files waiting for analysis, per source.
CREATE INDEX media_files_to_analyse ON media_files (source_id, analysis_version) WHERE presence = 'present';

-- +goose Down
DROP INDEX media_files_to_analyse;
DROP TABLE media_chapters;
DROP TABLE media_streams;
DROP TABLE media_analyses;
