/*
 * Minimal client for the ProtoFlix server API (api/openapi.yaml).
 * Browser sessions use HttpOnly cookies; mutating requests carry the CSRF
 * token read from the protoflix_csrf cookie (__Host- prefixed over HTTPS).
 */

import { t } from '../i18n'

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly retryAfter: number
  readonly fields: Record<string, string>
  /** The request's correlation id, also in the server's log line (ADR 0053): what a person gives their admin. */
  readonly correlationId: string
  /** The rest of the problem's body: what a refusal carries beside it (a sign-in's second-factor challenge, ADR 0060). */
  readonly body: Record<string, unknown>

  constructor(status: number, code: string, message: string, retryAfter = 0, fields: Record<string, string> = {}, correlationId = '', body: Record<string, unknown> = {}) {
    super(message)
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
    this.fields = fields
    this.correlationId = correlationId
    this.body = body
  }
}

/** The short reference shown to a person: enough for the admin to find the line (they search by prefix). */
export const shortReference = (id: string) => id.slice(0, 12)

export function csrfToken() {
  for (const part of document.cookie.split(';')) {
    const [k, ...v] = part.trim().split('=')
    if (k === '__Host-protoflix_csrf' || k === 'protoflix_csrf') return decodeURIComponent(v.join('='))
  }
  return ''
}

/*
 * A 401 says the session is gone (expired, revoked, signed out elsewhere): whoever
 * follows the session (serverSession.ts) is told, so the app goes back to the sign-in
 * screen instead of showing every page in error.
 */
let unauthenticated: (() => void) | null = null
export function onUnauthenticated(f: () => void) {
  unauthenticated = f
}

/** Calls the API and decodes JSON; throws ApiError for problem responses and network failures. */
export async function api<T>(
  path: string,
  init: { method?: string; body?: unknown; signal?: AbortSignal; headers?: Record<string, string>; /** Outlives the page. */ keepalive?: boolean } = {},
): Promise<T> {
  const method = init.method ?? 'GET'
  const headers: Record<string, string> = { Accept: 'application/json', ...init.headers }
  if (init.body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && method !== 'HEAD') headers['X-CSRF-Token'] = csrfToken()

  let res: Response
  try {
    res = await fetch(path, {
      method,
      keepalive: init.keepalive,
      headers,
      credentials: 'include',
      body: init.body === undefined ? undefined : JSON.stringify(init.body),
      signal: init.signal,
    })
  } catch (e) {
    if (e instanceof DOMException && e.name === 'AbortError') throw e
    throw new ApiError(0, 'network', t.errors.api.network)
  }
  if (res.status === 204) return undefined as T
  const type = res.headers.get('Content-Type') ?? ''
  const json = type.includes('json') ? await res.json().catch(() => null) : null
  if (res.status === 401) unauthenticated?.()
  if (!res.ok) {
    const retry = Number(res.headers.get('Retry-After') ?? 0) || 0
    const ref = typeof json?.correlation_id === 'string' ? json.correlation_id : (res.headers.get('X-Request-ID') ?? '') // i18n-ignore: header name
    throw new ApiError(res.status, json?.code ?? `http_${res.status}`, json?.detail ?? json?.title ?? t.errors.api.status(res.status), retry, json?.errors ?? {}, ref, json && typeof json === 'object' ? json : {})
  }
  if (json === null) throw new ApiError(res.status, 'not_json', t.errors.api.notJson)
  return json as T
}
