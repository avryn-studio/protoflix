-- +goose Up

-- The state of the project's services, checked by the service itself, for the
-- status page of the site (/etat/). Times are Unix milliseconds.
CREATE TABLE service_state (
    service TEXT    PRIMARY KEY,
    up      INTEGER NOT NULL CHECK (up IN (0, 1)),
    since   INTEGER NOT NULL,
    checked INTEGER NOT NULL,
    detail  TEXT    NOT NULL DEFAULT ''
);

-- Each change, up or down, kept 90 days.
CREATE TABLE service_events (
    id      INTEGER PRIMARY KEY,
    service TEXT    NOT NULL,
    up      INTEGER NOT NULL CHECK (up IN (0, 1)),
    at      INTEGER NOT NULL,
    detail  TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX service_events_at ON service_events (at);

-- +goose Down
DROP TABLE service_events;
DROP TABLE service_state;
