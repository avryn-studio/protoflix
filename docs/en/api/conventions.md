<!-- translated from docs/api/conventions.md sha256:e53f8497c6f065adba80930f60cd6a6ccfcefc5ac23b37d3dd5ee6208d50943a -->

# API conventions

The reference contract is [`api/openapi.yaml`](../../api/openapi.yaml) (OpenAPI 3.1, ADR 0007). It is still a draft: only `/livez`, `/readyz` and `/api/v1/server/info` are implemented. The contract is validated by `openapi-spec-validator`; in CI, it will be a validator chosen in phase 1.

## Versioning

- `/api/v1` prefix. A compatible addition (optional field, endpoint, **response** enumeration value) stays in v1. Clients must therefore ignore unknown fields and plan a fallback for unknown enumeration values.
- Any breaking change (removal, renaming, change of meaning) requires `/api/v2` and a coexistence period.
- `info.version` follows SemVer: `0.x` while the contract is a draft.

## Format

- JSON in `snake_case`. Dates are in RFC 3339 UTC format (`2026-11-05T14:58:00Z`). Durations and positions are **integer milliseconds** (`duration_ms`, `position_ms`), and sizes are bytes (`size_bytes`).
- Identifiers are opaque and prefixed (`itm_…`, ADR 0008). They must never be parsed on the client side.
- An absent field means "unknown or not applicable"; `null` is only used when the schema declares it.
- Displayable texts returned by the server (plan reasons, error messages) follow the account's `Accept-Language` language. Clients rely on the `code` values, never on the text.

## Errors

The format is `application/problem+json` (RFC 9457):

```json
{
  "type": "https://protoflix.invalid/problems/storage_offline",
  "title": "Stockage hors ligne",
  "status": 503,
  "code": "storage_offline",
  "detail": "La source de ce titre est momentanément injoignable.",
  "correlation_id": "01JD8Y2…"
}
```

- `code` is **stable** and serves as the translation key on the client side. The list (`ErrorCode`) only ever grows.
- A response to a non-administrator never contains a path, an FFmpeg argument, a trace or an SQL message.
- `correlation_id` is also returned in the `X-Request-ID` header and appears in the logs.

| HTTP | Use |
|---|---|
| 400 / 422 | Malformed or invalid request (`validation_failed`, with `errors[]` per field) |
| 401 | `unauthenticated`, `session_expired` |
| 403 | `forbidden`, `age_restricted`, `remote_access_denied`, `module_disabled` |
| 404 | Object absent **or not visible**: the two are not distinguished, to prevent enumeration |
| 409 | `conflict`, `last_admin`, `session_interrupted` |
| 410 | `invitation_expired` |
| 423 | `quick_code_locked` |
| 429 | `rate_limited`, with `Retry-After` |
| 503 | `storage_offline`, `transcoder_unavailable`, `resources_exhausted`, with `Retry-After` where relevant |
| 507 | `quota_exceeded` |

## Pagination

- By cursor: `?limit=50&cursor=…` → `{ "items": [...], "next_cursor": "…" | null }`.
- The cursor is opaque and encodes the sort key and the identifier; sorting is therefore stable even if items are added.
- `limit` is capped at 200. Small bounded collections (libraries, devices) return a plain array.

## Idempotency and concurrency

- `Idempotency-Key` on the creation of a playback session, on scans and on downloads. The same key with the same body returns the same response for 24 h; the same key with a different body returns `409`.
- Playback progress updates carry `seq` and `client_event_at`, and old events are ignored.
- Changes to administrable resources will later accept `If-Match` / `ETag` (planned).

## Authentication

- Web: `__Host-protoflix_session` cookie, plus the `X-CSRF-Token` header on every mutating method.
- Native and TV: `Authorization: Bearer`.
- Media: playback token in the path (`/api/v1/media/s/{jeton}/…`), short-lived, bound to a playback session and renewed through `GET /api/v1/playback/sessions/{id}`.

## Real time

`GET /api/v1/events` over SSE. Each message carries `event: <topic>.<type>` (for example `jobs.updated`, `libraries.scan_progress`), an `id` that allows resuming through `Last-Event-ID`, and JSON `data`. The stream is filtered according to the session's permissions: a non-admin only receives their own jobs, uploads and downloads, and the invalidations of the catalogue visible to them.

## Mapping to the current web client

The view models in `web/src/data/types.ts` map as follows:

| Web | API | Gap to close |
|---|---|---|
| `MediaSummary.extent` (text "2 h 14 min") | `duration_ms` / `child_count` | Formatting is to be done on the client side (i18n) |
| `TechBadge` ("4K UHD") | `TechBadge` (`2160p`, `hdr10`…) | Labels are to be translated on the client side |
| `resume.remainingMin` | `position_ms`, `duration_ms` | Computed on the client side |
| `PlaybackSession.reasons: string[]` | `reasons: PlanReason[]` (code + message) | The client displays the message and can rely on the code |
| `ServerHealth.uptime` (text) | `uptime_ms` | Formatting on the client side |
| `LibrarySource.path` | `library.admin.sources[].path` | Present only for an admin |
