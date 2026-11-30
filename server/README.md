# ProtoFlix — server

Go module of the ProtoFlix backend: one `protoflix` binary whose roles (`api`, `worker`, `scanner`) can run in a single process or be split. Architecture: [`../docs/architecture`](../docs/architecture), decisions: [`../docs/adr`](../docs/adr).

## State

Phase 1 (lots 1a–1f) and phase 2 lots 2a–2b (storage, libraries, scanner) are done:

- configuration from `PROTOFLIX_*` variables, validated at startup;
- JSON logs (`log/slog`), correlation ID per request, structured `problem+json` errors;
- `GET /livez`, `GET /readyz` (checks the database), `GET /api/v1/server/info`;
- graceful shutdown on SIGINT/SIGTERM;
- embedded SQLite database (ADR 0019): WAL, one writer connection with `BEGIN IMMEDIATE`, a read-only pool, STRICT tables;
- instance lock: a single coordinator per data directory, released by the OS even after a crash;
- refusal to start when the data directory is on a network filesystem (Linux: NFS/SMB/CIFS/Ceph…; Windows: network drives and UNC paths);
- `goose` migrations embedded in the binary, with a verified backup before migrating an existing database;
- `backup create | verify | restore`;
- UUIDv7 identifiers and their prefixed public form (ADR 0008);
- OpenTelemetry metrics (Prometheus format) and traces (OTLP/HTTP, off by default); trace and span IDs in logs; access logs carry the route pattern, never the raw path;
- admin listener (off by default): `/metrics`, `/debug/pprof/`;
- identity (ADR 0009): first-run setup (home network only), single-use invitations, one account per person, devices with remembered accounts, opaque rotating session tokens (cookies for browsers, bearer tokens for native clients), 4-digit quick code bound to a device, per-account rights, CSRF protection, throttling of guesses.

- durable job queue (ADR 0006): leases, heartbeats, retries with backoff, dead letter, cancellation, recurring maintenance, admin API `/api/v1/jobs`; workers reach it through `jobs.Source` (ADR 0020);
- server-sent events `/api/v1/events`, filtered per account.

- confined read-only access to media (`internal/storage`, `os.Root`); libraries and sources with health probes, `/api/v1/libraries`.

- scanner (`internal/scanner`): confined walk, settling of files being copied, renames keep identity, deletions only after confirmation, safeguards against unmounted shares.

Not there yet: media analysis (ffprobe), catalogue and identification, playback, remote workers. The `worker` and `scanner` roles start and wait, with no handler registered, and never open the database (ADR 0020).

## Build and run

Requires Go 1.27. No C toolchain: the SQLite driver is pure Go (`modernc.org/sqlite`).

```bash
go build -o bin/protoflix ./cmd/protoflix
./bin/protoflix serve              # http://127.0.0.1:8096, creates data/protoflix.db
./bin/protoflix serve -roles api
./bin/protoflix migrate status
./bin/protoflix migrate up         # server stopped; backs up first
./bin/protoflix backup create      # safe while the server runs
./bin/protoflix backup verify data/backups/<file>.db
./bin/protoflix backup restore data/backups/<file>.db   # server stopped; old files kept
./bin/protoflix config check
./bin/protoflix version
```

| Variable | Default | |
|---|---|---|
| `PROTOFLIX_HTTP_ADDR` | `127.0.0.1:8096` | listen address |
| `PROTOFLIX_DATA_DIR` | `data` | state (SQLite database `protoflix.db`, `protoflix.lock`, `backups/`), caches, temporary segments; **must be on a local disk** |
| `PROTOFLIX_AUTO_MIGRATE` | `false` | migrate an existing database at startup (after a backup) instead of refusing to start; a new database is always initialised |
| `PROTOFLIX_ADMIN_ADDR` | — | admin listener (`/metrics`, `/debug/pprof/`), unauthenticated: keep it on loopback, never behind the public proxy |
| `PROTOFLIX_OTLP_ENDPOINT` | — | OTLP/HTTP collector for traces, e.g. `http://127.0.0.1:4318`; nothing is exported when empty |
| `PROTOFLIX_LOCAL_NETWORKS` | loopback, RFC 1918, link-local, ULA | CIDRs treated as the home network (remote-access rights, quick code, first-run setup) |
| `PROTOFLIX_ALLOWED_ORIGINS` | — | extra browser origins allowed with cookies, e.g. `http://localhost:5173` |
| `PROTOFLIX_FFMPEG_PATH` | `ffmpeg` found on `PATH` | absolute path of the ffmpeg binary used by live TV; when none is found, live TV answers `tv_unavailable` and the rest of the server runs |
| `PROTOFLIX_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `PROTOFLIX_ROLES` | `api,worker,scanner` | roles to run; `api` makes the process the coordinator, the only one that opens the database |
| `PROTOFLIX_TRUSTED_PROXIES` | — | IPs/CIDRs allowed to set `X-Forwarded-For` |
| `PROTOFLIX_SHUTDOWN_TIMEOUT` | `15s` | graceful shutdown limit |

## Database rules

Every write goes through `sqlitedb.DB.WithTx`, on the single writer connection. Keep transactions short: no network, FFmpeg or media file I/O inside them, and never call the writer again from inside a transaction (the only connection is busy). Reads use `DB.Reader()`.

Schema changes are new files in `migrations/` (`NNNNN_name.sql`, with `-- +goose Up` and, when possible, `-- +goose Down`). Queries live in `queries/`. Regenerate the typed code after changing either:

```bash
scripts/sqlc.sh        # sqlc 1.31.1 in its official Docker image
```

The generated package `internal/sqlitedb/dbgen` is committed.

## Checks

```bash
scripts/check.sh          # gofmt, go vet, staticcheck, tests, govulncheck
scripts/check.sh --full   # + race detector, sqlc drift, OpenAPI validation (Docker)
```

The tests include two guards:

- `internal/archtest` checks the dependency rules of `docs/architecture/domains.md` on the real import graph (who may use the database, start processes, depend on the transport);
- `internal/transport/httpapi/contract_test.go` fails when a served route is missing from `api/openapi.yaml`.

`go.mod` pins the toolchain to go1.27.3 (standard-library security fixes found by govulncheck); an older local Go downloads it automatically. CI (`.github/workflows/server.yml`) runs `scripts/check.sh --full`.

## Layout

```text
cmd/protoflix/              entry point and subcommands
internal/app/               wiring, lifecycle of the roles, coordinator database startup
internal/platform/          config, logging, buildinfo, apierror, id (UUIDv7), telemetry
internal/events/            in-process event bus behind the SSE stream
internal/jobs/              durable queue (Queue), workers (Runner), Source interface
internal/library/           libraries, sources, source probing (domain + sqlstore)
internal/scanner/           file discovery and reconciliation (domain + sqlstore)
internal/storage/           confined access to media files, root validation
internal/identity/          accounts, invitations, devices, sessions, quick codes, rights (domain)
internal/identity/sqlstore/ SQLite adapter of identity.Store
internal/sqlitedb/          open, single writer, instance lock, migrations, backup, local-disk check
internal/sqlitedb/dbgen/    code generated by sqlc (do not edit)
internal/transport/httpapi  routing, middleware, handlers
migrations/                 SQL migrations embedded in the binary
queries/                    SQL sources for sqlc
scripts/                    sqlc.sh
```
