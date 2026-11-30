-- +goose Up

-- The library guardian (ADR 0032): a SHA-256 of every file, the disks the
-- sources live on, and what it saw. Nothing is ever written in a library.

-- The reference sum of a file, with the state it had when it was read: a
-- change of size or date is a replacement, the same size and date with
-- another content a corruption.
CREATE TABLE file_checksums (
    file_id     BLOB    PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    algo        TEXT    NOT NULL DEFAULT 'sha256' CHECK (algo = 'sha256'),
    digest      BLOB    NOT NULL CHECK (length(digest) = 32),
    size_bytes  INTEGER NOT NULL CHECK (size_bytes >= 0),
    mtime_ns    INTEGER NOT NULL,
    -- Inode change time (0 where the system has none): no program can set
    -- it, and silent corruption never moves it.
    ctime_ns    INTEGER NOT NULL DEFAULT 0,
    -- ok; mismatch: same size and date, another content (seen_digest);
    -- unreadable: a read error, or two reads that disagree.
    state       TEXT    NOT NULL CHECK (state IN ('ok', 'mismatch', 'unreadable')),
    seen_digest BLOB    CHECK (seen_digest IS NULL OR length(seen_digest) = 32),
    detail      TEXT    NOT NULL DEFAULT '',
    hashed_at   INTEGER NOT NULL,
    verified_at INTEGER NOT NULL,
    due_at      INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX file_checksums_due ON file_checksums (due_at);
CREATE INDEX file_checksums_state ON file_checksums (state) WHERE state <> 'ok';
CREATE INDEX file_checksums_digest ON file_checksums (digest);

-- A disk (or a volume whose disks cannot be told) holding a source or the
-- server's data. The row outlives the disk: the day it no longer answers,
-- the guardian still knows what was on it.
CREATE TABLE guardian_disks (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    disk_key     TEXT    NOT NULL UNIQUE CHECK (length(disk_key) BETWEEN 1 AND 300),
    -- disk: a physical disk; volume: a file system whose disks are unknown
    -- (FUSE, btrfs, ZFS, Windows); network: a share.
    kind         TEXT    NOT NULL CHECK (kind IN ('disk', 'volume', 'network')),
    label        TEXT    NOT NULL DEFAULT '',
    server_data  INTEGER NOT NULL DEFAULT 0 CHECK (server_data IN (0, 1)),
    -- Last health read (JSON): volumes, space, read-only, I/O errors, SMART.
    health       TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(health)),
    first_seen_at INTEGER NOT NULL,
    last_seen_at  INTEGER NOT NULL
) STRICT;

-- The disks a source depends on, as last seen. A redundant volume (software
-- RAID 1, 5, 6, 10) loses nothing with one disk.
CREATE TABLE guardian_source_disks (
    source_id  BLOB    NOT NULL REFERENCES library_sources (id) ON DELETE CASCADE,
    disk_id    BLOB    NOT NULL REFERENCES guardian_disks (id) ON DELETE CASCADE,
    redundant  INTEGER NOT NULL DEFAULT 0 CHECK (redundant IN (0, 1)),
    seen_at    INTEGER NOT NULL,
    PRIMARY KEY (source_id, disk_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX guardian_source_disks_disk ON guardian_source_disks (disk_id);

-- What the guardian saw. Warnings and critical events are alerts until the
-- admin acknowledges them or the cause goes away (resolved_at).
CREATE TABLE guardian_events (
    id              BLOB    PRIMARY KEY CHECK (length(id) = 16),
    kind            TEXT    NOT NULL CHECK (kind IN ('corrupted', 'unstable', 'unreadable', 'replaced', 'rewritten', 'recovered', 'accepted',
                                                     'disk_absent', 'read_only', 'low_space', 'smart_failing', 'smart_degrading', 'smart_stale', 'io_errors')),
    severity        TEXT    NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    file_id         BLOB    REFERENCES media_files (id) ON DELETE CASCADE,
    disk_id         BLOB    REFERENCES guardian_disks (id) ON DELETE CASCADE,
    detail          TEXT    NOT NULL DEFAULT '',
    at              INTEGER NOT NULL,
    acknowledged_at INTEGER,
    resolved_at     INTEGER
) STRICT;
CREATE INDEX guardian_events_open ON guardian_events (at DESC) WHERE acknowledged_at IS NULL AND resolved_at IS NULL AND severity <> 'info';
CREATE INDEX guardian_events_file ON guardian_events (file_id) WHERE file_id IS NOT NULL;
CREATE INDEX guardian_events_disk ON guardian_events (disk_id) WHERE disk_id IS NOT NULL;
CREATE INDEX guardian_events_at ON guardian_events (at DESC);

-- +goose Down
DROP TABLE guardian_events;
DROP TABLE guardian_source_disks;
DROP TABLE guardian_disks;
DROP TABLE file_checksums;
