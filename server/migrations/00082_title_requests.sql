-- +goose Up

-- Module « Demandes » (ADR 0071): titles the server does not have, asked to the
-- administrators. A request is a work (or one season of a series), named by its
-- TMDB id; several accounts can ask for the same one.
CREATE TABLE title_requests (
    id          BLOB    PRIMARY KEY CHECK (length(id) = 16),
    kind        TEXT    NOT NULL CHECK (kind IN ('movie', 'series')),
    tmdb_id     TEXT    NOT NULL CHECK (length(tmdb_id) BETWEEN 1 AND 32),
    -- -1: the film, or the whole series. 0: the specials.
    season      INTEGER NOT NULL DEFAULT -1 CHECK (season >= -1 AND (season = -1 OR kind = 'series')),
    -- What TMDB said when it was asked: shown without asking again.
    title       TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    year        INTEGER,
    poster_path TEXT    NOT NULL DEFAULT '',
    age_min     INTEGER,
    state       TEXT    NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'accepted', 'refused')),
    -- The administrator's word on a refusal.
    reason      TEXT    NOT NULL DEFAULT '' CHECK (length(reason) <= 280),
    created_at  INTEGER NOT NULL,
    decided_at  INTEGER,
    -- Everyone who asked can open it: the request is closed.
    arrived_at  INTEGER
) STRICT, WITHOUT ROWID;
-- One open request per work and season: whoever asks again joins it.
CREATE UNIQUE INDEX title_requests_open ON title_requests (kind, tmdb_id, season) WHERE state <> 'refused' AND arrived_at IS NULL;

CREATE TABLE title_request_askers (
    id           BLOB    PRIMARY KEY CHECK (length(id) = 16),
    request_id   BLOB    NOT NULL REFERENCES title_requests (id) ON DELETE CASCADE,
    account_id   BLOB    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    -- For the administrators only.
    note         TEXT    NOT NULL DEFAULT '' CHECK (length(note) <= 280),
    asked_at     INTEGER NOT NULL,
    withdrawn_at INTEGER,
    -- This account can open the title. Rights differ, so does the moment.
    arrived_at   INTEGER,
    UNIQUE (request_id, account_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX title_request_askers_account ON title_request_askers (account_id, asked_at DESC);

-- +goose Down
DROP TABLE title_request_askers;
DROP TABLE title_requests;
