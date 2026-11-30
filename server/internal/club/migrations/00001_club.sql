-- +goose Up

-- The accounts of protoflix.club (ADR 0045). Times are Unix milliseconds.
CREATE TABLE accounts (
    id               TEXT    PRIMARY KEY,
    email            TEXT    NOT NULL UNIQUE CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
    name             TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    password_hash    TEXT    NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    email_verified   INTEGER NOT NULL DEFAULT 0 CHECK (email_verified IN (0, 1)),
    created_at       INTEGER NOT NULL,
    last_seen        INTEGER NOT NULL DEFAULT 0,
    suspended        INTEGER NOT NULL DEFAULT 0 CHECK (suspended IN (0, 1)),
    suspended_reason TEXT    NOT NULL DEFAULT '',
    -- The TOTP secret, sealed with the key file (AES-GCM). Pending until a first code.
    totp_secret      BLOB,
    totp_pending     BLOB,
    totp_last_step   INTEGER NOT NULL DEFAULT 0,
    -- Being an author is a state of the account, not a role.
    author_name      TEXT,
    author_terms     TEXT,
    author_since     INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE UNIQUE INDEX accounts_author_name ON accounts (lower(author_name)) WHERE author_name IS NOT NULL;

-- Recovery codes, as HMACs: shown once, used once.
CREATE TABLE recovery_codes (
    account_id TEXT NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    hash       TEXT NOT NULL,
    PRIMARY KEY (account_id, hash)
) STRICT;

-- Sessions by cookie: only the SHA-256 of the cookie is kept.
CREATE TABLE sessions (
    id              TEXT    PRIMARY KEY,
    hash            TEXT    NOT NULL UNIQUE,
    account_id      TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    device          TEXT    NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    last_seen       INTEGER NOT NULL,
    confirmed_until INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX sessions_account ON sessions (account_id);

-- Links sent by mail: verify, signin, reset, email. Used once.
CREATE TABLE links (
    hash       TEXT    PRIMARY KEY,
    account_id TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (kind IN ('verify', 'signin', 'reset', 'email')),
    data       TEXT    NOT NULL DEFAULT '',
    expires_at INTEGER NOT NULL
) STRICT;

-- A sign-in waiting for its TOTP code.
CREATE TABLE challenges (
    hash       TEXT    PRIMARY KEY,
    account_id TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0
) STRICT;

-- Roles of the team. The permissions are fixed in the code; a role is a set of them.
CREATE TABLE roles (
    id          TEXT    PRIMARY KEY,
    name        TEXT    NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 60),
    description TEXT    NOT NULL DEFAULT '',
    permissions TEXT    NOT NULL DEFAULT '[]',
    builtin     INTEGER NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
    locked      INTEGER NOT NULL DEFAULT 0 CHECK (locked IN (0, 1)),
    created_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE account_roles (
    account_id TEXT NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    role_id    TEXT NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    PRIMARY KEY (account_id, role_id)
) STRICT;
CREATE INDEX account_roles_role ON account_roles (role_id);

INSERT INTO roles (id, name, description, permissions, builtin, locked, created_at) VALUES
 ('owner', 'Propriétaire', 'Toutes les permissions. Ce rôle ne se modifie ni ne se supprime.',
  '["submissions.review","submissions.publish","reports.handle","ratings.moderate","accounts.read","accounts.manage","roles.assign","roles.manage","audit.read"]', 1, 1, 0),
 ('admin', 'Administrateur', 'Toutes les permissions, sauf la gestion des rôles.',
  '["submissions.review","submissions.publish","reports.handle","ratings.moderate","accounts.read","accounts.manage","roles.assign","audit.read"]', 1, 0, 0),
 ('reviewer', 'Relecteur', 'La file de relecture des modules communautaires et leur publication.',
  '["submissions.review","submissions.publish"]', 1, 0, 0),
 ('moderator', 'Modérateur', 'Les signalements, les avis et la lecture des comptes.',
  '["reports.handle","ratings.moderate","accounts.read"]', 1, 0, 0);

-- Personal API tokens (pfc_…), for pfrepo community. Only their SHA-256 is kept.
CREATE TABLE api_tokens (
    id          TEXT    PRIMARY KEY,
    hash        TEXT    NOT NULL UNIQUE,
    account_id  TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    permissions TEXT    NOT NULL DEFAULT '[]',
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL,
    last_used   INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX api_tokens_account ON api_tokens (account_id);

-- The team's journal. No foreign key: it outlives the accounts it names.
CREATE TABLE audit (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    at         INTEGER NOT NULL,
    actor_id   TEXT    NOT NULL DEFAULT '',
    actor_name TEXT    NOT NULL DEFAULT '',
    action     TEXT    NOT NULL,
    target     TEXT    NOT NULL DEFAULT '',
    detail     TEXT    NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX audit_at ON audit (at);
-- The service never changes nor removes an entry, except those older than a year.
-- +goose StatementBegin
CREATE TRIGGER audit_no_update BEFORE UPDATE ON audit BEGIN SELECT RAISE(ABORT, 'the journal is append-only'); END;
-- +goose StatementEnd

-- What can be followed, rated and reported: the modules of the signed index, the
-- community modules published, and ProtoFlix itself.
CREATE TABLE catalog (
    module     TEXT    PRIMARY KEY,
    name       TEXT    NOT NULL,
    version    TEXT    NOT NULL DEFAULT '',
    sequence   INTEGER NOT NULL DEFAULT 0,
    community  INTEGER NOT NULL DEFAULT 0 CHECK (community IN (0, 1)),
    updated_at INTEGER NOT NULL
) STRICT;
INSERT INTO catalog (module, name, updated_at) VALUES ('protoflix', 'ProtoFlix', 0);

CREATE TABLE follows (
    id         TEXT    PRIMARY KEY,
    account_id TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    target     TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE (account_id, target)
) STRICT;
CREATE INDEX follows_target ON follows (target);

CREATE TABLE ratings (
    id            TEXT    PRIMARY KEY,
    account_id    TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    module        TEXT    NOT NULL,
    stars         INTEGER NOT NULL CHECK (stars BETWEEN 1 AND 5),
    text          TEXT    NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    hidden        INTEGER NOT NULL DEFAULT 0 CHECK (hidden IN (0, 1)),
    hidden_reason TEXT    NOT NULL DEFAULT '',
    UNIQUE (account_id, module)
) STRICT;
CREATE INDEX ratings_module ON ratings (module);

-- Reports stay for the team when their author leaves, without the name.
CREATE TABLE reports (
    id          TEXT    PRIMARY KEY,
    reporter_id TEXT    REFERENCES accounts (id) ON DELETE SET NULL,
    target_kind TEXT    NOT NULL CHECK (target_kind IN ('module', 'rating')),
    target_id   TEXT    NOT NULL,
    target_name TEXT    NOT NULL DEFAULT '',
    category    TEXT    NOT NULL CHECK (category IN ('security', 'broken', 'misleading', 'rights', 'other')),
    text        TEXT    NOT NULL,
    state       TEXT    NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'in_progress', 'resolved', 'dismissed')),
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
) STRICT;
CREATE INDEX reports_reporter ON reports (reporter_id);

CREATE TABLE report_messages (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    report_id TEXT    NOT NULL REFERENCES reports (id) ON DELETE CASCADE,
    sender    TEXT    NOT NULL CHECK (sender IN ('member', 'staff')),
    text      TEXT    NOT NULL,
    at        INTEGER NOT NULL
) STRICT;

-- Submissions (ADR 0039, package submissions). A module id belongs to the first
-- author who sends it; it stays taken when the account goes.
CREATE TABLE module_owners (
    module     TEXT PRIMARY KEY,
    account_id TEXT REFERENCES accounts (id) ON DELETE SET NULL
) STRICT;

CREATE TABLE submissions (
    id         TEXT    PRIMARY KEY,
    account_id TEXT    NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    module     TEXT    NOT NULL,
    version    TEXT    NOT NULL,
    name       TEXT    NOT NULL,
    state      TEXT    NOT NULL,
    size       INTEGER NOT NULL,
    sha256     TEXT    NOT NULL,
    report     TEXT    NOT NULL DEFAULT 'null',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX submissions_account ON submissions (account_id);
CREATE INDEX submissions_state ON submissions (state);

CREATE TABLE submission_messages (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    submission_id TEXT    NOT NULL REFERENCES submissions (id) ON DELETE CASCADE,
    sender        TEXT    NOT NULL CHECK (sender IN ('author', 'reviewer')),
    text          TEXT    NOT NULL,
    at            INTEGER NOT NULL
) STRICT;

-- Small values of the service: the last index seen, and so on.
CREATE TABLE kv (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE kv;
DROP TABLE submission_messages;
DROP TABLE submissions;
DROP TABLE module_owners;
DROP TABLE report_messages;
DROP TABLE reports;
DROP TABLE ratings;
DROP TABLE follows;
DROP TABLE catalog;
DROP TABLE audit;
DROP TABLE api_tokens;
DROP TABLE account_roles;
DROP TABLE roles;
DROP TABLE challenges;
DROP TABLE links;
DROP TABLE sessions;
DROP TABLE recovery_codes;
DROP TABLE accounts;
