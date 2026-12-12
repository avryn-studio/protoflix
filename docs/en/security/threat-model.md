<!-- translated from docs/security/threat-model.md sha256:189fc31b59b70fb50a7251fad84ab423828f56b8fe4665daddb3d660263a3f7b -->

# Threat model

> Status: **largely implemented, reviewed on 2026-11-07** ([report, open decisions and remaining risks](review-2026-11-07.md)). This document sets the requirements; where it describes something other than the code, the report prevails.
>
> Last revision: 2026-11-05. Reference framework: OWASP API Security Top 10 (2023 edition).

## 1. Scope

ProtoFlix is a self-hosted media server, installed by an administrator for their household and people close to them, often exposed to the Internet behind a reverse proxy. The model covers:

- the `protoflix` binary: the coordinator (`api` role, the only one that opens the database) and the `worker` and `scanner` roles, local or **remote** (ADR 0020);
- the embedded SQLite database `protoflix.db` (ADR 0019);
- the internal coordinator ↔ workers API (`/internal/v1`, disabled by default);
- the FFmpeg/ffprobe child processes;
- mounted storage (local disks, SMB/NFS mounted by the OS);
- external metadata providers;
- clients (web, then native) through the `/api/v1` REST API and the SSE streams.

- the Downloads module (HTTP, BitTorrent through a confined module) and per-account private libraries.

Out of scope: the security of the host operating system, of the reverse proxy itself, of the NAS and of the home network, beyond configuration recommendations.

## 2. Assets

| Asset | Why it matters | Sensitivity |
|---|---|---|
| Accounts, hashed passwords, session tokens, quick codes | Takeover of the server or of an account | Critical |
| Administrator role | Access to all configuration, system paths, logs | Critical |
| Original media files | Personal library, often irreplaceable; must never be modified or deleted by the server | Critical (integrity) |
| Host file system outside the libraries | Arbitrary read = leak of secrets (`/etc`, keys, configuration) | Critical |
| SQLite database `protoflix.db` and its backups (catalogue, manual corrections, progress, history) | "The library is sacred": loss = loss of human work | High |
| Per-account private data: history, "My list", progress, preferences | Personal data, reveals habits (including children's); private even from the application admin | High (confidentiality) |
| Private library (personal photos, videos, music) | Intimate content, never visible to other accounts | Critical (confidentiality) |
| Legal liability of the administrator | The Downloads module can redistribute content (BitTorrent seeding) from their IP address | High |
| Machine resources (CPU, GPU, disk, bandwidth) | Abuse makes the server unusable for the whole household | Medium |
| Configuration secrets (provider API keys, secrets encryption key, worker tokens) | Impersonation towards providers; a stolen worker token makes it possible to claim jobs and receive payloads | High |
| Raw system paths | Reveal the host's layout, make other attacks easier | Medium |

## 3. Actors

| Actor | Assumed access | Typical motivation / risk |
|---|---|---|
| **Legitimate viewer** | `adult` or `child` account, local or remote network | Mistakes, curiosity: trying to open a library not shared with them, getting round an age limit, reading another account's private library |
| **Relative on a shared device** | Physical access to a TV or a browser where several accounts are remembered | Guessing or having watched a 4-digit quick code to open someone else's account (a child into a parent's, for example) |
| **Malicious guest** | Valid account provided by the administrator | Enumerating other users' objects (BOLA), escalating to admin, exhausting resources (multiple transcodes), exfiltrating files in bulk |
| **Internet attacker** | No account, access to the exposed port | Credential stuffing, brute force, vulnerability scanning, exploitation of unauthenticated endpoints, SSRF, reading arbitrary paths |
| **Hostile media file** | Placed in a library, uploaded to a private library, or fetched by the Downloads module | Exploiting a parsing flaw in FFmpeg/ffprobe, resource bomb (resolution, number of tracks, duration), reference to network protocols (playlists, `concat`) |
| **Compromised or malicious metadata provider** | HTTP responses consumed by the worker | Injected content (stored XSS through a synopsis), booby-trapped images, redirects to internal addresses (SSRF), gigantic responses |
| **Malicious BitTorrent peer / download source** | BitTorrent network, remote HTTP server | Booby-trapped files, malicious file names (`../`), giant torrents, incoming connections to the BitTorrent client, peer surveillance (attributing an IP address to a share) |
| **Curious application administrator** | `admin` role in the application | Viewing another account's history or private library: **forbidden by the application** (server-side check) |
| **Compromised remote worker, or stolen worker token** | Network access to the internal API with a valid token | Claiming jobs to read their payloads, returning forged results (poisoned catalogue), saturating the queue, reading the sources the worker sees |
| **Careless administrator** | Root access to the host, admin role | Direct exposure without TLS, weak password, `TRUSTED_PROXIES` too broad, writable mounts, untested backups, running as root |

## 4. Trust boundaries

```mermaid
flowchart LR
  subgraph Internet["Internet / untrusted network"]
    C[Web and native clients]
    A[Attacker]
    MP[Metadata providers]
  end

  subgraph Edge["Host: exposed perimeter"]
    RP[TLS reverse proxy]
  end

  subgraph Host["Host: protoflix system user"]
    API[protoflix api role]
    WK[protoflix worker / scanner roles]
    FF[FFmpeg / ffprobe processes<br/>unprivileged, isolated]
    TMP[(Temporary segments<br/>artwork cache)]
    DL[Confined BitTorrent module<br/>to install, off by default]
    Q[(Downloads<br/>quarantine area)]
  end

  subgraph Data["Data"]
    DB[(SQLite protoflix.db<br/>0600 file, local disk)]
    LIB[(Shared libraries<br/>mounted read-only)]
    PRIV[(Private libraries<br/>per account, quota)]
  end

  C -- HTTPS --> RP
  A -- HTTPS --> RP
  RP -- local HTTP + X-Forwarded-* --> API
  API --> DB
  RW[Remote worker<br/>other machine, optional] -- "internal API over TLS + worker token" --> API
  RW -- validated paths, source_id mapping --> LIB
  API -- validated paths --> LIB
  WK -- validated paths --> LIB
  WK -- typed arguments --> FF
  API -- typed arguments --> FF
  FF -- read-only --> LIB
  FF -- write --> TMP
  API -- read --> TMP
  WK -- filtered outbound HTTPS --> MP
  WK -- filtered outbound HTTP --> SRC[Download sources]
  DL -- BitTorrent peers --> PEERS[BitTorrent peers]
  DL --> Q
  WK -- verified import --> PRIV
  WK -- verified import --> LIB
  API -- file upload --> PRIV
```

Boundaries to defend explicitly:

1. **Internet → reverse proxy → API**: every request is untrusted; `X-Forwarded-*` headers are only accepted from `PROTOFLIX_TRUSTED_PROXIES`.
2. **API → storage**: an opaque identifier is resolved to a path on the server side; no path supplied by a client is ever opened.
3. **Go orchestrator → FFmpeg**: FFmpeg processes hostile data; it receives arguments built from a typed plan, never a shell string.
4. **Worker → external providers**: responses are untrusted data; outbound destinations are controlled (SSRF). **Done** for metadata (batch 2e, `internal/platform/outbound`):
   - declared hosts only, private addresses refused after DNS resolution, no environment proxy;
   - redirects checked, HTTPS only, responses limited in size;
   - images served only as JPEG, PNG or WebP (no SVG), with `Content-Security-Policy: default-src 'none'`.
5. **BitTorrent module → server**: the module and its files are untrusted; the server only imports from quarantine after checks.
6. **Coordinator ↔ remote worker** (ADR 0020): the worker is never a source of truth. It never accesses the database; it receives self-contained payloads and returns results that the coordinator **validates** before applying them.
7. **Account ↔ account**: an account's private data and private library are inaccessible to other accounts, admin included.
8. **Stored content → clients**: external or manual metadata is rendered as text, never as HTML.

## 5. STRIDE threats by component

Column key: S = spoofing, T = tampering, R = repudiation, I = information disclosure, D = denial of service, E = elevation of privilege.

### 5.1 HTTP API (`api` role)

| Cat. | Threat | Planned measure |
|---|---|---|
| S | Theft or replay of a session token | Random opaque tokens (≥ 256 bits), stored hashed, `HttpOnly; Secure; SameSite=Lax` cookie, revocation, sliding expiry (see `authn-authz.md`) |
| S | Credential stuffing / brute force | Rate limiting per account and per IP, progressive lockout, Argon2id, audit log of failures |
| S | Quick code guessed or watched on a shared device | Bound to the (account, device) pair, valid only after a password sign-in on that device, 5 attempts then password required, can be disabled remotely; never sufficient for a sensitive action |
| S | Replay of an invitation | Hashed code, single use, expiry, revocable |
| I | Application admin reading another account's history, "My list" or private library | Domain services refuse any actor other than the owner, admin included; no admin endpoint returns the list or the private library. **Exception decided on 2026-11-07**: the playback history, which each account can erase (`authn-authz.md` §7) |
| T | CSRF on cookie-based actions | `Origin`/`Sec-Fetch-Site` check + synchronised CSRF token for every unsafe method authenticated by cookie |
| T | Modification of unauthorised fields (mass assignment) | Explicit input schemas per operation, unknown fields rejected, server fields (role, owner, state) never read from the body |
| R | Admin action denied | Append-only `audit_events`: actor, action, object, timestamp, IP, result |
| I | Access to another user's object (BOLA) | Object check in the domain layer (see `authn-authz.md` §6), systematic tests per endpoint |
| I | Leak of paths, FFmpeg arguments, traces | Structured errors with stable codes; technical details reserved for admin views; log redaction |
| D | Expensive requests (huge pagination, search) | Caps on page size, body size and duration; `ReadHeaderTimeout`/`IdleTimeout` timeouts; rate limiting per route |
| E | User calling an admin endpoint | Role-based authorisation on the `/api/v1/admin/*` group **and** a check in the service; automated negative tests |

### 5.2 Media delivery (Direct Play, HLS, subtitles, artwork)

| Cat. | Threat | Planned measure |
|---|---|---|
| S | Sharing a segment URL outside the session | Playback token bound to the playback session and to the user, short-lived; revoked when the session stops |
| I | Directory traversal (`../`), outgoing symbolic link | No client path; resolution by identifier; opening constrained to the library root (`os.Root` to be evaluated); symlinks outside the root refused |
| I | Reading a file from a library not granted | The playback token is only issued after checking access to the library, the age limit and the account's remote access |
| D | Massive parallel downloads | Limit on connections and bitrate per session and per user; configurable number of simultaneous sessions per user |

### 5.3 Transcoding engine (FFmpeg)

| Cat. | Threat | Planned measure |
|---|---|---|
| T / E | Argument or command injection | `exec.CommandContext` with separate arguments, never a shell; arguments derived from a typed plan; client values validated against an allowlist |
| I | Network reads or reads of arbitrary files through FFmpeg protocols (`concat`, `http`, playlists) | `-protocol_whitelist file` (or `file,pipe` if needed) for local inputs; risky demuxers disabled or controlled |
| E | Exploitation of a demuxer/decoder flaw | Unprivileged account, no write access to media, isolated working directory, seccomp/AppArmor to be evaluated; FFmpeg kept up to date |
| D | Resource bomb | Memory/CPU/process limits (cgroups through systemd), timeouts, caps on resolution/duration/tracks before launch, Resource Manager |

Details: `transcoder-hardening.md`.

### 5.4 Worker and scanner

| Cat. | Threat | Planned measure |
|---|---|---|
| T | Silent removal of titles after an unmount | Distinct source states, confirmation window, never an implicit deletion (see architecture §5.3 of the brief) |
| D | Booby-trapped directory tree (link loops, millions of files) | Symlinks outside the root not followed, loop detection, depth caps, interruptible incremental scan |
| I / S | SSRF through a provider or artwork URL | Dedicated outbound HTTP client: `https` schemes only, private/loopback/link-local addresses refused after DNS resolution, redirects limited and rechecked, bounded size and duration |
| T | Content injected by a provider | Metadata handled as text; images re-decoded and re-encoded before caching; provenance kept |

### 5.5 SQLite database (ADR 0019)

| Cat. | Threat | Planned measure |
|---|---|---|
| T / I | SQL injection | Parameterised queries generated by `sqlc`; dynamic queries with bound parameters only; no concatenated SQL; SQLite extensions not loadable (`load_extension` disabled) |
| I | Direct read of the file by another user of the host | `protoflix.db`, `-wal` and `-shm` as `0600`, directory as `0750`, owner `protoflix`; no database exposed on the network, as there is no database server |
| I | Leak through backups | Backup files as `0600`; warning: they contain the accounts' private data, to be encrypted off the machine |
| T / D | Corruption (partial hot copy, database on a network mount, full disk) | Refusal to start on SMB/NFS; backup only through `VACUUM INTO` or the backup API; `PRAGMA integrity_check` after restore; writes cleanly refused below a free-space threshold |
| D | Monopolisation of the write lock (long transaction, stream of writes) | A single write connection, short transactions, grouped writes, bounded `busy_timeout`; `protoflix_db_write_wait_seconds` metric |
| D | Data loss | Tested backups and restore (`docs/operations/backup-restore-upgrade.md`) |

### 5.5 bis Internal API and remote workers (ADR 0020)

| Cat. | Threat | Planned measure |
|---|---|---|
| S | Theft or replay of a worker token | One token per worker, stored hashed, revocable; passed through a file, never on the command line; TLS mandatory outside `localhost`; mTLS to be evaluated in phase 6 |
| I | Internal API exposed to the Internet | Separate listener (`PROTOFLIX_INTERNAL_ADDR`) disabled by default, never published by the reverse proxy; `protoflix doctor` warns if it is reachable from outside |
| T | Compromised worker returning forged results (analysis, metadata, import) | The coordinator validates every result: schema, bounds, consistency with the claimed job (identifier, valid lease, holding worker). The result is applied idempotently, never overwriting a locked manual correction; the sending worker is recorded in the audit |
| I | Worker reading more than necessary | The worker never sees the database or account data; payloads contain `(source_id, rel_path)` and only the data the job needs; source mapping is limited to what the administrator declares |
| T / I | Relay of transcoding segments | The playback token is checked by the coordinator; clients never contact the worker; segment names validated (same pattern as the public API); responses bounded in size and duration |
| D | Worker that claims jobs without processing them | Short leases with heartbeat, cap on simultaneous jobs per worker, revocation of the worker by the administrator |
| E | Incompatible internal API version | Version announced at registration, explicit refusal on incompatibility |

### 5.6 Real-time streams (SSE)

| Cat. | Threat | Planned measure |
|---|---|---|
| I | Subscription to other users' events | Server-side filtering by user and by role before sending |
| D | Connections opened in bulk | Cap on SSE connections per session and overall, periodic heartbeat, closed when the session expires |

### 5.7 Downloads module (ADR 0017)

Disabled by default; enabled by the admin, authorised account by account, limited destinations (shared library with explicit write permission, or the account's private library). Automatic import and analysis after download.

| Cat. | Threat | Planned measure |
|---|---|---|
| I / S | SSRF through an HTTP link supplied by an account (internal addresses, router interface, NAS) | Same filtered outbound client as for providers: `https`/`http` only, private, loopback, link-local and multicast addresses refused **after** DNS resolution and at every redirect, limited redirects, no credentials sent |
| T / E | Hostile file fetched then analysed automatically | Download into a quarantine area outside the libraries; size and type checks; ffprobe analysis under the same confinement as other files (`transcoder-hardening.md`) |
| T | Malicious file names in a torrent (`../`, absolute paths, reserved names) | Names recomputed by the server; directory tree normalised and confined to the quarantine; no path from the torrent is used as is |
| I | Network exposure of the BitTorrent client: incoming ports, DHT, host's public IP visible to peers | BitTorrent client in a **confined module** (`downloads.bittorrent`, separate process, ADR 0017 and 0024), with no access to the libraries or the database where the kernel has Landlock; without Landlock, the server says so before installing; incoming port **closed by default**; the admin interface explains that the public IP is visible to peers |
| R / legal | **Outgoing sharing (seeding) = redistribution** for which the administrator is legally liable | Seeding **disabled by default** (stops when the download ends); explicit activation with a warning; audit of every download (account, source, destination) |
| D | Disk or bandwidth saturation | Per-account and global quotas, rate limit, bounded number of simultaneous downloads, refusal below a free-space threshold |
| E | Import into a shared library without permission | Destination designated by identifier and checked in the service (explicit write permission), never by path |

Legal liability: the product does not check whether downloaded content is lawful. Enabling the module states that the administrator bears the liability, consistent with personal non-commercial use (PRODUCT.md).

### 5.7 bis External modules (ADR 0024)

Code from elsewhere runs on the server, by decision of the administrator. What bounds it:

| Threat | Countermeasure | What remains |
|---|---|---|
| Stolen repository | It only holds the index key: it can hold back updates, not make anything else run | **It can hold them back as long as it serves signed indexes, without the servers noticing**: no date bounds the root |
| Stolen publishing key | Revocation by the root, permanent, which also stops what is installed | Until a server has run a new check, it does not know |
| Stolen root key | Offline, never on a server | A new version of ProtoFlix is needed |
| Rollback to a vulnerable version | Sequence, index and root numbers never go back down, including after a purge | Deleting `DATA_DIR/modules/.store` erases them: that already requires the account's permissions |
| Unofficial module passing itself off as another | Identifier starting with `x.`, permanent notice, source fixed at installation | The displayed name remains free |
| Booby-trapped archive (link, outgoing path, bomb) | Unpacking through `os.Root`, bounded types and sizes, modes never taken from the archive | — |
| Hostile module while running | Landlock, seccomp, broker (ADR 0024) | **Without Landlock, full access to the account's files**, which the administrator is told before installation |
| A hostile module's data during a copy | Nothing is followed, anything unreadable is left out, the size is checked before the copy | Its disk is not yet bounded, and inflated data block its updates: it then has to be erased |
| Client module that points to a file on the server | It only gives names, opened by the server under `os.Root` in the folder set by the administrator; links refused | — |
| Module that targets the local network | With `network_configured`, only the addresses entered by the administrator, with no default value: same protocol, same machine, same port, and no redirect followed | — |
| Hostile or booby-trapped subtitles | UTF-8 text only, with timings, with no control characters, 2 MiB at most, stored outside the libraries under a name chosen by the server | Their content is shown as is to the player, which displays it as text |
| New module inheriting from an old one | Data and settings erased at first installation, secrets included | — |


### 5.8 Private library and file upload (ADR 0018)

| Cat. | Threat | Planned measure |
|---|---|---|
| I | Leak between accounts (playback, search, thumbnails, "Continue watching", SSE events, admin playback table) | Library = `Library` with an owner; owner filter in the SQL of every query; artwork and thumbnails served under access control; systematic "two accounts" and "admin" tests |
| T / I | Path traversal on upload (`../`, absolute names, links) | Client file name kept as **metadata** only; storage under a server-generated name in the account's private root |
| T / E | Hostile file uploaded | Type determined by content analysis, not by extension; confined ffprobe analysis; images re-encoded for thumbnails; `Content-Type` set by the server, `X-Content-Type-Options: nosniff`, suitable `Content-Disposition` |
| D | Quota exceeded, giant or endless upload | Announced size mandatory, quota reserved before the upload and checked during it, resumable upload in bounded chunks, incomplete uploads purged after a TTL |
| I | Application admin viewing the content | Forbidden on the server side; the admin only sees quota usage (`authn-authz.md` §7) |

## 6. OWASP API Security Top 10 (2023) review

| Risk | Application to ProtoFlix | Planned measure | Planned verification |
|---|---|---|---|
| **API1 — Broken Object Level Authorization** | Media, libraries (including private ones), playback sessions, progress, "My list", devices, downloads, jobs: all addressed by identifier | Opaque identifiers (not guessable, but **this is not access control**); each domain service receives the actor and checks access to the object; SQL queries filtered by accessible libraries | "Two users" test suite: every endpoint called with the other user's object must return `404`/`403` |
| **API2 — Broken Authentication** | Sign-in, native tokens, quick code, invitations | Argon2id, opaque hashed sessions per (account, device), quick code bound to the device and limited to 5 attempts, hashed single-use invitations, progressive lockout, admin TOTP MFA (phase 6) | Automated brute-force tests, expiry and revocation tests |
| **API3 — Broken Object Property Level Authorization** | Admin fields (paths, FFmpeg arguments, IP) in shared responses; server fields that can be modified | Separate admin / viewer response schemas; explicit input DTOs, unknown fields rejected | Contract tests: no `path` field or diagnostics in non-admin responses |
| **API4 — Unrestricted Resource Consumption** | Transcoding, scans, search, downloads, database write lock | Resource Manager, session limits per user, caps on pagination/body/duration, rate limits, disk quotas | Load and saturation tests, rejection metrics |
| **API5 — Broken Function Level Authorization** | `/api/v1/admin/*` endpoints, user management, job retries | Role checked in the router **and** in the service | Negative tests for each admin route with an `adult` account and a `child` account; tests where the admin tries to read private data |
| **API6 — Unrestricted Access to Sensitive Business Flows** | Invitations, password reset, Downloads module, upload to the private library | Single-use, expiring invitations, issued by an admin; Downloads disabled by default and authorised per account; per-account quotas; rate limits | Tests on invitation reuse |
| **API7 — Server Side Request Forgery** | Metadata providers, artwork URLs, **HTTP download links supplied by accounts**, future IPTV sources | Filtered outbound client (see §5.4 and §5.7) applied to every URL, including after a redirect | Tests with URLs to `127.0.0.1`, `169.254.169.254`, `::1`, redirects, DNS rebinding |
| **API8 — Security Misconfiguration** | Exposure without TLS, permissive CORS, proxy headers, debug mode | Listens on `127.0.0.1` by default, CORS closed by default, `TRUSTED_PROXIES` empty by default, `pprof` disabled in production, configuration validated at start-up | Start-up test with invalid configurations; admin configuration diagnostics |
| **API9 — Improper Inventory Management** | Undocumented endpoints, old versions | OpenAPI as the source of truth, contract test that fails if a route is not documented; deprecation policy | Inventory test of registered routes against the specification |
| **API10 — Unsafe Consumption of APIs** | Metadata provider responses | Schema validation, bounded sizes, timeouts, content handled as text, images re-encoded | Tests with malformed, giant, slow responses |

## 7. Known residual risks

- **FFmpeg flaws**: parsing hostile media is a broad attack surface. Confinement reduces the impact but does not remove it; responsiveness to FFmpeg updates is an operational obligation.
- **Server exposed by the administrator without a reverse proxy or TLS**: the product can warn (configuration diagnostics) but cannot entirely prevent it.
- **Compromise of an administrator account**: full access by design. Mitigation: MFA (phase 6), audit, shorter admin sessions.
- **Playback tokens in URLs**: they can appear in the reverse proxy's logs or in the history. Mitigation: short lifetime, binding to the session, revocation when it stops.
- **SMB/NFS mounts**: the effective permissions depend on the host system; ProtoFlix can only guarantee read-only access if the administrator mounts read-only.
- **4-digit quick code**: 10,000 combinations; a person who knows or has watched the code opens the account on that device. Accepted as a local convenience, limited to the device and to 5 attempts, can be disabled remotely.
- **System administrator access to private data**: confidentiality between accounts is enforced by the application; anyone who controls the host, the database, the storage or the backups can read this data (no end-to-end encryption).
- **Downloads**: the product can neither check whether content is lawful nor guarantee the absence of booby-trapped files; the module stays disabled by default.
- **Compromised remote worker**: result validation limits catalogue poisoning, but a compromised worker reads the files of the sources it sees and the content of the jobs it claims. Mitigation: only enrol trusted machines, revocable tokens, minimal source mapping.
- **Access to the database file**: anyone who can read `protoflix.db` or its backups (root, the `protoflix` account, a backup copy) reads all the data, including the accounts' private data. The database is not encrypted at rest in V1.
- **No external audit**: no penetration test has been carried out yet.

## 8. Revision

This model is reviewed with each new family of APIs, before BitTorrent is enabled, when music arrives, when live TV arrives (IPTV sources = new SSRF surface), and before each public release (phase 6).
