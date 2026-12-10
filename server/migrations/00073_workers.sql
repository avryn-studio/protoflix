-- +goose Up
-- Remote workers (ADR 0020, V2 step 3a): another machine that takes jobs from this
-- server through its internal API, never opening the database. Enrolled by an
-- administrator, who gets the token once; only its SHA-256 is kept. Revoking a
-- worker removes its row: its token stops at the next request, and the jobs it
-- held come back when their lease runs out.
CREATE TABLE workers (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    name         TEXT    NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 64),
    token_hash   BLOB    NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_at   INTEGER NOT NULL,
    -- What it said at its last request: when, its version, the job types it runs.
    last_seen_at INTEGER,
    version      TEXT    NOT NULL DEFAULT '',
    types        TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(types))
) STRICT;

-- +goose Down
DROP TABLE workers;
