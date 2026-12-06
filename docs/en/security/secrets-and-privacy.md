<!-- translated from docs/security/secrets-and-privacy.md sha256:091642a67761d5ebb0c6714bc3fcd9c7f191398558a6bdff503b9eb3cf7e3165 -->

# Secrets and privacy

> Status (2026-11-10): **largely implemented**. Done: encryption of secrets entered by hand (AES-256-GCM, key `DATA_DIR/protoflix.key`), privacy between accounts and the private library, no telemetry, external services turned off by default, displayed configuration masked. **Planned**, and marked as such below: `*_FILE` variables for each secret, `protoflix secrets rotate`, export of an account's data.

## 1. Configuration and secrets kept apart

| Category | Examples | Where |
|---|---|---|
| Non-sensitive configuration | listen address, log level, active roles, directories, quotas, `TRUSTED_PROXIES` | `PROTOFLIX_*` variables or a readable configuration file |
| Secrets | provider API keys, encryption key for stored secrets, remote worker tokens (ADR 0020). There is no database password: SQLite is a local file protected by its permissions (`0600`, owner `protoflix`) | separate secrets file or `*_FILE` variables pointing to a file |

Rules:

- (Planned) Each secret will be able to be supplied through `PROTOFLIX_<NOM>_FILE` (compatible with Docker secrets and systemd's `LoadCredential=`). The direct variable remains accepted for development.
- Secrets files must be `0600` (or `0640` with a dedicated group), owned by `root` or `protoflix`. At start-up, the server **warns** (it does not refuse, so as not to break Docker) if the file is world-readable.
- The configuration diagnostic (`/api/v1/admin/config` and CLI command) shows which keys are present, never their values (`****`).
- Secrets entered in the admin interface (e.g. a provider's API key) are stored in the database **encrypted** (AES-256-GCM) with a key kept outside the database (`DATA_DIR/protoflix.key`, 32 random bytes, created at first start-up as `0600` if missing). A backup of the database without this key does not give access to these secrets. The backup procedure documents this.

## 2. Rotation

| Secret | Rotation |
|---|---|
| Remote worker token | Revocation in the administration, then `protoflix worker enroll` for a new token, placed in the worker's `PROTOFLIX_WORKER_TOKEN_FILE` file; no restart of the coordinator |
| Provider API keys | Replaceable live from the admin |
| Secrets encryption key | Rotation with the `protoflix secrets rotate` command (planned): re-encryption in a transaction, old key kept until the end |
| Session tokens | No signing key (opaque sessions); global revocation possible by an admin |

## 3. Log redaction

Never logged: passwords, quick codes, invitation codes, session/refresh/playback tokens, `Authorization` and `Cookie` headers, API keys, worker tokens, authentication request bodies.

Measures:

- Dedicated types for secrets (the `LogValue` method of `slog.LogValuer` returning `****`) so that an accidental inclusion is masked.
- HTTP access middleware that logs method, **template** route (`/api/v1/media/s/{token}/...`), status, duration, and not the raw URL.
- System paths: only in admin-level logs, never in responses to a non-admin.
- FFmpeg stderr output: kept for admin diagnostics, truncated, with library paths replaced by identifiers in non-admin views. An FFmpeg failure logs its command (the input becomes `<input>`) and its last 20 lines of stderr (`error_detail`, ADR 0053).
- Recent errors in memory (`GET /api/v1/admin/errors`, admin only): the same content as the log, bounded, with keys that name a secret masked; nothing survives a restart.
- OpenTelemetry traces: no attribute containing a token, cookie, body or full path.

## 4. Personal data collected

| Data | Purpose | Default retention |
|---|---|---|
| E-mail, display name, colour, role, rights | Account | Lifetime of the account |
| Password hash, quick code hashes | Authentication | Lifetime of the account / of the device |
| Playback preferences (audio and subtitle languages, quality) | Playback experience | Lifetime of the account |
| Playback progress | Resuming | Lifetime of the account |
| "My list" | Viewer's choice | Lifetime of the account |
| Watch history | "Already watched", resuming | Unlimited by default, **erasable by the account**; maximum duration configurable by the admin |
| Private library (files and derived metadata) | Personal storage | Until deleted by the account or until the account is deleted |
| Devices (name, type, user agent, last IP) and sessions | Security, revocation, remembered accounts | 90 days after expiry or revocation |
| Downloads (source, destination, account) | Audit, accountability | 1 year (with the audit) |
| Detailed playback events (`playback_events`) | Diagnostics | 30 days |
| Audit log (IP, action) | Security | 1 year, configurable |
| Application logs | Operations | Rotation by size and age (14 days by default) |

Principle: minimal collection. No geolocation, no device fingerprinting, no behavioural analysis.

## 5. Export and deletion

- **Export** (planned): an account can export its data (preferences, progress, "My list", history, devices) in JSON format, and retrieve the files of its private library.
- **Account deletion** by the admin: deletes preferences, progress, "My list", history, sessions, devices, quick codes **and the private library** (files included, after a confirmation that states the volume concerned without showing its content); audit entries are kept, with the account pseudonymised, until the end of their retention.
- **History erasure** by the account: immediate, including the plays seen by the administrator, without affecting catalogue corrections (which are not the viewer's personal data).

## 6. Privacy between accounts

- History, "My list", progress, playback preferences and private library are **private to the account**. The application admin manages rights but **does not see** this data: the refusal is enforced by the server services, not just hidden in the interface (details and minimal exceptions: `authn-authz.md` §7).
- **A limit to state honestly**: this data is not end-to-end encrypted. The person who administers the **machine** (root, access to the `protoflix.db` file, to the storage or to the backups) can technically read it. The account information text says so.
- Backups contain this data and must be protected accordingly (`docs/operations/backup-restore-upgrade.md`).

## 7. No external telemetry

- By default, the server sends **no** data to its authors or to any third party: no usage statistics, no crash reports, no silent update check.
- The only outgoing connections by default: the metadata providers configured by the admin (ADR 0016). The Downloads module (turned off by default), once turned on, adds connections to the requested sources and, for BitTorrent, to peers, who then see the host's public IP address.
- External modules (ADR 0024): no repository is contacted until the administrator starts a search or an installation. The request carries no identifier and no statistics, and the repository sees the server's IP address. Once turned on, a module contacts the hosts it has declared.
- Updates (ADR 0027) are **turned off by default**. When turned on, they check for a version once a day: the source sees the installed version and the machine's IP address. The official source (`updates.protoflix.club`) does not write the address down. It keeps only, per day, the number of checks from each version (`docs/operations/club.md`, « Compteurs de téléchargements »).
- The notification relay (ADR 0034) is **turned off by default** (`PROTOFLIX_PUSH_RELAY` empty). When turned on, it only receives end-to-end encrypted messages: it only sees a handle, a public key, a size and a time.
- Error reports (ADR 0053) **never leave without the administrator**.
  - Sending is a switch in the server's settings, **turned off by default**. While it is off, reports can only be copied, and the server contacts nothing.
  - When on, a report leaves on the administrator's “Send”, or automatically if they chose so after a reminder of what is sent.
  - The address is the project's by default. `PROTOFLIX_ERROR_REPORTS_URL` changes it, or removes the switch with `off`.
  - A report is made of fields chosen one by one: version, system, engine, code location, error types and class, FFmpeg options and reduced output, count and days. Never free error text, a path, a title, an email or IP address, a host name, an exact time or an identifier (account, session, request, item, installation).
  - The receiving end (`protoflix.club/api/error-reports`) sees the server's IP address and does not write it down.
  - The administrator sees each report before it leaves. They can change their mind in Management › Server › Recent errors.
- Any other future feature that would contact an external service will also be **turned off by default**, described precisely and able to be turned on by the admin.
- OTLP export (ADR 0012) is turned off by default and only points to a destination chosen by the admin.

## 8. Metadata providers

Requests sent to providers only contain information about the titles (title, year, identifiers), never information about accounts or what they watch. The content of private libraries is **never** sent to an external provider without an explicit action by the owning account.
