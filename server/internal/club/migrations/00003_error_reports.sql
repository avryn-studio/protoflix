-- +goose Up

-- Error reports that ProtoFlix servers send when their admin chose to
-- (ADR 0053, lot 1). One row per kind of error and server version: the
-- latest report received, how many reports and how many occurrences they
-- counted. Nothing names a server or a person: no address, no account, no
-- installation id; the report itself was checked against the allowlist
-- (errorreport.Validate) before it was kept. Times are Unix milliseconds,
-- those of the reception; rows not seen for 90 days are forgotten.
CREATE TABLE error_reports (
    fingerprint TEXT    NOT NULL CHECK (length(fingerprint) = 16),
    version     TEXT    NOT NULL CHECK (length(version) BETWEEN 1 AND 64),
    level       TEXT    NOT NULL CHECK (level IN ('WARN', 'ERROR')),
    component   TEXT    NOT NULL DEFAULT '',
    message     TEXT    NOT NULL,
    source      TEXT    NOT NULL DEFAULT '',
    report      TEXT    NOT NULL,
    reports     INTEGER NOT NULL DEFAULT 1,
    occurrences INTEGER NOT NULL DEFAULT 0,
    first_at    INTEGER NOT NULL,
    last_at     INTEGER NOT NULL,
    -- The team's view of it: new, known (being looked at), fixed, ignored.
    state       TEXT    NOT NULL DEFAULT 'new' CHECK (state IN ('new', 'known', 'fixed', 'ignored')),
    PRIMARY KEY (fingerprint, version)
);
CREATE INDEX error_reports_last ON error_reports (last_at);

-- The owner holds every permission; the admin every one but the roles'.
UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'error_reports.read')
WHERE id IN ('owner', 'admin') AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'error_reports.read');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(roles.permissions) WHERE value != 'error_reports.read')
WHERE id IN ('owner', 'admin');
DROP TABLE error_reports;
