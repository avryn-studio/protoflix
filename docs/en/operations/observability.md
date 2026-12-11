<!-- translated from docs/operations/observability.md sha256:fb7ef8de7651eaba7e0ce9b5c25b1519adb003a4f0f4e71eb3467ce8049f9491 -->

# Observability and diagnostics

> Status as of 2026-11-05 (batch 1c): **implemented and tested**: `/livez`, `/readyz` (database check), JSON logs with `correlation_id`, `trace_id` and `span_id`, HTTP, database, build and runtime metrics on the administration listener, OpenTelemetry traces exportable in OTLP/HTTP, `pprof`. **Planned**: playback, job, scan and worker metrics (they arrive with their domains), admin diagnostics `/api/v1/admin/*`. Related decision: ADR 0012.

Observability is part of the product: an administrator who has never read the code must be able to understand why a title starts slowly, why a transcode fails and what limits a session.

## 1. Health

| Endpoint | Role | Authentication |
|---|---|---|
| `GET /livez` | The process responds (no dependency checked) | None |
| `GET /readyz` | Ready to serve: SQLite database open and writable, migrations up to date, roles started. On a remote worker: coordinator reachable | None; minimal response (`ok` / `not ready`), without details |
| `GET /api/v1/server/info` | Name, public API version | None; no sensitive information (no FFmpeg version, OS, paths) |
| `GET /api/v1/admin/health` | Detailed state of dependencies, storage, accelerators | Admin |

`/livez` and `/readyz` must never return details that an attacker could exploit.

## 2. Logs

- `log/slog` with a JSON handler in production, text in development (`PROTOFLIX_LOG_FORMAT`).
- Output on stdout/stderr, for journald or the Docker driver; since V2, also to rotating files in the data folder (see below).
- Levels: `debug` (development), `info` (notable business events: start-up, scan finished, session started/ended), `warn` (recoverable degradation: source unreachable, retry), `error` (failure requiring attention).
- Common fields: `time`, `level`, `msg`, `correlation_id`, `trace_id` and `span_id` (added automatically when the context carries a valid span, implemented); depending on the context `user_id` (opaque), `playback_session_id`, `job_id`, `job_type`, `library_id`.
- **Correlation ID**: `X-Request-ID` accepted from a trusted proxy if it is well formed, otherwise generated; returned in the response and in each structured error (`request_id`), propagated to jobs created by the request.
- Redaction: see `docs/security/secrets-and-privacy.md` §3. Never a token, cookie, password or authentication body; system paths only in events intended for the admin.

### Tracing an error back (implemented 2026-11-28)

`platform/logging` adds what the context carries to every line logged **with a context**:

- for a request: `correlation_id`, then `account_id` and `session_id` once the caller is authenticated (opaque API ids, never a name);
- for a job: `job_id` and `job_type`.

A key already on the line is never repeated.

From `warn` up, two more fields are added:

- `source`: `{function, file, line}`, the place in the code;
- `error_detail`, when the error has details. An FFmpeg failure puts there its command (with `file:<input>` instead of the path), its `exit_code` and the last 20 lines of `stderr`.

A request that fails on the server's side writes a `request failed` line. It is at `error` for a 500 and at `warn` for a coded 5xx. The line carries:

- `method`, `route` and the route's id parameters (`route.itemId`…; never a parameter that is not an id);
- `status`, `code`, `error` and `error_types` (the Go types of the chain of causes);
- in `source`, the handler that gave up.

The user sees the same `correlation_id` in the error answer:

```sh
journalctl -u protoflix -o cat | grep '"correlation_id":"4f2a…"'
```

Without `journalctl`, `GET /api/v1/admin/errors` (admin only) returns the `warn` and `error` lines since start-up:

- grouped by level, component, message and code location, with a count and the latest 5 lines of each group;
- filtered with `?level=error` or `?correlation_id=…`;
- cleared with `DELETE`.

All of it is bounded to 200 groups, with values cut at 4 KiB and secret keys masked. The Management › Server › Recent errors page shows them.

The report of an error for the ProtoFlix team is built from an allowlist, with nothing personal (`GET /api/v1/admin/errors/{groupId}/report`, ADR 0053). A window offers it to the admin at each important error. It can be copied. If the admin switched sending on in the server's settings (off by default), it can also be sent to the project, on a “Send” or automatically if they chose so. `PROTOFLIX_ERROR_REPORTS_URL` changes the address; `off` removes the choice. A 5xx error shows the user “Reference:” and the first 12 characters of the `correlation_id`; the recent errors page finds it.

### Format, level, crashes and the apps' errors (2026-11-29)

- **Format.** `PROTOFLIX_LOG_FORMAT=text` writes readable lines, for development; `json` stays the default, for journald.
- **Level changed for a while.**
  - `PUT /api/v1/admin/logging {"level":"debug","minutes":60}` (admin) writes all the detail. When the time is up (60 min by default, a day at most), the log goes back by itself to the level of `PROTOFLIX_LOG_LEVEL`.
  - The Recent errors page offers it in one click: “Detailed for 1 h”.
  - Warnings and errors are still kept for that page, even when the log is set to `error`.
- **Request and job context.** A line written during a request or a job carries its `correlation_id`, `account_id` or `job_id`, when it is written with the context (`InfoContext`, `WarnContext`…). 188 server lines moved to these variants on 2026-11-29. A new line written where a `ctx` or a request is in scope must do the same: the `TestLogLinesKeepTheirContext` test (`server/internal/archtest`) refuses a warning or an error that forgets it.
- **Crashes.**
  - A panic nothing recovers (a goroutine outside the HTTP handlers and the jobs) stops the server. Go then writes its stack to `DATA_DIR/crash.log` (`debug.SetCrashOutput`).
  - At the next start, the server writes a “server crashed (previous run)” error. It is grouped by the place in the code that crashed (the first frame outside the runtime), and carries the reason and the stack.
  - The admin sees it in the recent errors and in the reports window.
- **A 5xx answer** moves the `http request` access line up to a warning.
- **The apps' errors** (`POST /api/v1/me/client-errors`).
  - The web, the TV and the phone report what they saw on their side. It is written to the log under `app.web`, `app.tv` or `app.mobile`: as an error if the app stopped, as a warning otherwise.
  - Grouping is by error type and by screen. The screen is sent as a pattern: `/titre/{x}`, never the address with its values.
  - **Web**: exceptions nothing catches and rejected promises (except the server's refusals, already logged on its side) go as warnings. A page that could not draw goes as an error.
  - **TV and phone**: a crash is noted on the device (`crash-note.json`), then sent at the next start, once signed in.
  - Limits: 30 a minute per session; the same error once a minute from the web.

### Files, diagnostic, repeated errors and source maps (2026-12-11, V2)

- **Files on disk.** The log lines are also written to `DATA_DIR/logs/`, in JSON whatever `PROTOFLIX_LOG_FORMAT` says. The systemd or Docker journal goes on as before.
  - `protoflix.log` gets the lines. It is set aside at 10 MiB or after 24 h, then compressed (`protoflix-<UTC time>.log.gz`).
  - Set-aside files go after `PROTOFLIX_LOG_KEEP_DAYS` (14 days), and the oldest first when the folder holds more than `PROTOFLIX_LOG_MAX_MIB` (200 MiB).
  - `PROTOFLIX_LOG_DIR` changes the folder; `off` writes no file. A folder that refuses writing leaves a warning at start, and the journal goes on.
- **Diagnostic bundle** (`GET /api/v1/admin/diagnostic`, a button in Recent errors: "Copy" or "Download").
  - It holds the version and commit, the system, the engine, the server's folders (by their id), the conversion chains, the modules, the disks (without name or serial number), the recent errors as reports, and the last 400 lines of the log.
  - Everything goes through the error reports' reducer. Each log line is rebuilt from an allowlist: time to the second, level, message, component, code site; error reduced; numbers, booleans and single words. Ids, and any key that names a place, a person, a title or a secret, stay out.
- **An error that keeps coming back** tells the administrators (notification `errors.repeated`, the phone included):
  - 10 lines of one error (one group of the recent errors, level `ERROR`) within an hour;
  - one notification per error a day, one at most every 30 minutes; other errors repeating at the same time are counted in it (`others`);
  - warnings do not count, nor the lines of a request its client gave up (context canceled, `canceled`, or connection closed under a request: `EPIPE`, `ECONNRESET`).
- **Web source maps.** The production build makes them without the comment that points to them, and moves them out of `dist/` to `web/dist-maps/`. The server never serves a `.map`. `deploy/package/build.sh` keeps them in `dist/protoflix-<version>-web-sourcemaps.tar.gz`, which is not published. `node web/scripts/unmap.mjs <maps folder> [stack.txt]` reads the stack of an `app.web` error: each `assets/<name>.js:<line>:<column>` is followed by its place in the sources.

## 3. Metrics

OpenTelemetry instrumentation, exposed in Prometheus format on the **administration listener** (`PROTOFLIX_ADMIN_ADDR`, disabled by default, typically `127.0.0.1:9096`). This listener has no authentication: it stays on loopback or on a private network, and is never published through the reverse proxy. The server warns at start-up if it listens beyond loopback. The public listener never serves `/metrics` (tested).

**Cardinality rule**: labels have **bounded and known** values. Never a file name, path, title, user identifier, session identifier or raw URL as a label. HTTP routes are labelled with the **pattern** chosen by the router (`/api/v1/items/{itemId}`); any unrouted request falls under the single value `unmatched`, and unknown methods under `_OTHER`. A test sends arbitrary paths and checks that the set of labels stays bounded.

The names below are those exposed in Prometheus. **Implemented** (batch 1c):

| Metric | Type | Labels |
|---|---|---|
| `http_server_request_duration_seconds` | histogram | `http_request_method`, `http_route`, `http_response_status_code` (OpenTelemetry semantic convention) |
| `http_server_active_requests` | gauge | — |
| `protoflix_db_write_wait_seconds` | histogram | —: wait for the single writer and its lock (`BEGIN IMMEDIATE`). This is the main indicator of ADR 0019 |
| `protoflix_db_write_duration_seconds` | histogram | —: time during which a transaction holds the writer |
| `protoflix_db_write_transactions_total` | counter | `outcome` (`committed`, `rolled_back`, `begin_failed`, `commit_failed`) |
| `protoflix_db_connections_in_use` | gauge | `pool` (`writer`, `reader`) |
| `protoflix_db_connections_waits_total` | counter | `pool` |
| `protoflix_build_info` | gauge (always 1) | `version` |
| `protoflix_jobs_live` | gauge | `type`, `state` (`queued`, `running`, `retry_wait`) |
| `protoflix_jobs_oldest_ready_age_seconds` | gauge | `type`: age of the oldest ready job, that is, the queue latency |
| `protoflix_jobs_finished_total` | counter | `type`, `state` (terminal) |
| `protoflix_jobs_attempt_duration_seconds` | histogram | `type`, `outcome` (`succeeded`, `failed`, `cancelled`, `released`, `lease_lost`) |
| `go_*`, `process_*` | various | standard Prometheus collectors (memory, goroutines, GC, CPU, descriptors) |

**Planned**, to be added with their domain (indicative names):

| Metric (indicative name) | Type | Allowed labels |
|---|---|---|
| `protoflix_playback_sessions_active` | gauge | `mode` (`direct_play`, `remux`, `transcode`), `network` (`local`, `remote`) |
| `protoflix_playback_negotiation_duration_seconds` | histogram | `mode` |
| `protoflix_playback_time_to_first_segment_seconds` | histogram | `mode`, `accel` (`none`, `vaapi`, `qsv`, `nvenc`…) |
| `protoflix_playback_decisions_total` | counter | `mode`, `reason` (closed enumeration: `video_codec`, `audio_codec`, `container`, `bitrate`, `resolution`, `subtitle_burn_in`, `hdr_tonemap`, `policy`…) |
| `protoflix_transcode_engine_start_duration_seconds` | histogram | `accel` |
| `protoflix_transcode_speed_ratio` | histogram | `accel`, `video_codec_out` |
| `protoflix_engine_errors_total` | counter | `category` (`driver`, `codec`, `filter`, `input`, `resource`, `timeout`, `crash`) |
| `protoflix_jobs` | gauge | `type`, `state` |
| `protoflix_job_duration_seconds` | histogram | `type`, `outcome` |
| `protoflix_job_retries_total` | counter | `type` |
| `protoflix_job_queue_oldest_age_seconds` | gauge | `type` |
| `protoflix_downloads_active` | gauge | `kind` (`http`, `bittorrent`) |
| `protoflix_private_storage_used_bytes` | gauge | — (total, not per account) |
| `protoflix_storage_source_state` | gauge (0/1) | `state` (count per state, not per source) |
| `protoflix_scan_files_total` | counter | `outcome` (`discovered`, `changed`, `removed_confirmed`, `error`) |
| `protoflix_disk_free_bytes` | gauge | `area` (`data`, `cache`, `transcode`) |
| `protoflix_auth_failures_total` | counter | `kind` (`password`, `quick_code`, `invitation`, `token`) |
| `op` label on the write metrics | — | closed enumeration (`catalog`, `jobs`, `progress`, `auth`…), once these domains exist |
| `protoflix_db_size_bytes` | gauge | `file` (`main`, `wal`) |
| `protoflix_workers` | gauge | `kind` (`local`, `remote`), `state` (`online`, `offline`) |
| `protoflix_worker_jobs_active` | gauge | `worker` (name given at enrolment, number bounded by the administrator), `type` |
| `protoflix_job_leases_expired_total` | counter | `type`, `kind` (`local`, `remote`) |
| `protoflix_internal_api_requests_total` | counter | `route`, `status_class` |
| `protoflix_segment_relay_duration_seconds` | histogram | — (relay from coordinator to remote transcoding worker) |

The **per-source** state of a library (identifier, path) is exposed in the admin diagnostics, not as a metric. The standard Go runtime metrics (memory, goroutines, GC) are included.

Host CPU, memory, I/O and GPU: collected for the admin diagnostics and the Resource Manager; for complete monitoring of the host, the administrator uses their own tools (node_exporter, etc.).

## 4. Traces

- OpenTelemetry Go, **export disabled by default**: without a destination, spans are not even recorded. Enabled by `PROTOFLIX_OTLP_ENDPOINT` (OTLP/HTTP, for example `http://collector:4318`, `/v1/traces` added if needed) to a destination chosen by the administrator. A test checks that no span is produced without a destination, and that the export reaches a configured collector.
- **Implemented**: a server span per API request, named `METHOD /pattern`, in error for 5xx responses. The `/livez` and `/readyz` probes are not traced.
- Main spans: API request, playback decision, database access (per named sqlc query), job creation, job execution, engine launch, manifest generation, first segment available.
- W3C `traceparent` propagation accepted only from trusted proxies (**implemented and tested**): a direct client cannot choose the trace identifier.
- Forbidden attributes: tokens, cookies, bodies, full paths, file names.
- Sampling: **100 %** when export is enabled (implemented), which suits the volume of a household. Configurable sampling (for example 10 % of requests, 100 % of errors and playback negotiations) is planned if the volume requires it.

## 5. Administrator diagnostics

Exposed under `/api/v1/admin/*` (admin role) and in the admin area of the web client:

- server version and build, schema version, embedded SQLite version, size of `protoflix.db` and of the `-wal` file;
- registered workers (local or remote), version, announced capabilities, last heartbeat, current leases;
- FFmpeg: version, build options, encoders/decoders, and for each accelerator the state **detected / experimental / validated / not supported** (never "supported" on mere detection);
- host capacity: CPU, memory, GPU, load;
- library sources: state (`online`, `unavailable`, `permission_denied`, `io_error`), last seen, path (admin only);
- active sessions with their **playback plan**: what is played as is, remuxed, re-encoded, and why (a file from a private library appears as "Private content", without a title);
- usage of private library quotas per account (volume only, never the files); current and failed downloads if the module is enabled;
- active, failed and dead-letter jobs, with a structured error and a retry action;
- recent errors grouped by category;
- disk space and directory quotas;
- configuration diagnostics (keys present, non-sensitive values, warnings).

The real-time stream of sessions and jobs for the admin goes through SSE (ADR 0007).

## 6. Profiling

`net/http/pprof` (`/debug/pprof/`) is served only on the administration listener, so it is disabled as long as `PROTOFLIX_ADMIN_ADDR` is empty, and never on the public listener (**implemented**). The profiles are registered on a dedicated router, not on `http.DefaultServeMux`.

## 7. Acceptance criteria (to be turned into tests)

- Every error response contains a `request_id` that can be found in the logs.
- No metric has a label outside the allowed list (inventory test). **Done for HTTP routes**; the full inventory is to be extended with each domain.
- No log line contains a token or a cookie (test on the output of the integration suite).
- `/readyz` switches to "not ready" when the database is stopped, and comes back without a restart.
