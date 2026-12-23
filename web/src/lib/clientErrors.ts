import { api } from './api'
import { serverSessionNow } from './serverSession'
import { isStaleChunk, reloadForUpdate } from './staleBuild'

/*
 * The web interface's own errors, handed to its server (ADR 0053 § 5): the
 * admin finds them with the server's, under app.web. Only when signed in to
 * a real server (the demo has none); the same error once a minute at most;
 * never the address's values: the screen is sent as a pattern.
 */

const sent = new Map<string, number>()
let installed = false

let routePattern: (() => string) | null = null

/** Gives the reporter the route matched now, as declared in the code (App.tsx: "titre/:id"). */
export function setRoutePattern(f: () => string) {
  routePattern = f
}

/**
 * The screen an error happened on: the declared route, its parameters as {x}
 * ("/titre/{x}"); only when there is none, the address with every segment that
 * is not a plain word replaced. Never the address's values.
 */
export function screenOf(pattern: string, path: string): string {
  if (pattern) {
    const segs = pattern
      .split('/')
      .filter(Boolean)
      .map((s) => (/^[a-z][a-z-]{0,23}$/.test(s) ? s : '{x}'))
    return ('/' + segs.join('/')).slice(0, 120)
  }
  return wherePattern(path)
}

/** The address as a pattern: a segment that looks like an id or a name becomes {x}. */
export function wherePattern(path: string): string {
  const parts = path.split('?')[0].split('#')[0].split('/')
  return parts
    .map((p) => (p === '' || /^[a-z][a-z-]{0,23}$/.test(p) ? p : '{x}'))
    .join('/')
    .slice(0, 120)
}

/** The error's type, as the server accepts it: one word. */
export function kindOf(e: unknown): string {
  const name = e instanceof Error ? e.name || e.constructor?.name : typeof e
  return /^[A-Za-z_][A-Za-z0-9_.$]{0,80}$/.test(name ?? '') ? name : 'Error'
}

/**
 * Where the code failed: the stack's first frame in the site's own scripts, as
 * "assets/index-abc.js:1:2345" (the build's file, mapped back with its source
 * map), never the page's address or the server's host.
 */
export function frameOf(stack: string): string {
  for (const line of stack.split('\n')) {
    const m = /\/(assets\/[A-Za-z0-9._-]{1,100}\.js):(\d{1,7}):(\d{1,7})/.exec(line)
    if (m) return `${m[1]}:${m[2]}:${m[3]}`
  }
  return ''
}

/** Reports an error; never throws, never waits. */
export function reportClientError(e: unknown, fatal: boolean) {
  // A part of an older version, gone since an update: the page reloads with the new one.
  if (isStaleChunk(e) && reloadForUpdate()) return
  if (serverSessionNow().state !== 'signed_in') return
  const kind = kindOf(e)
  const where = screenOf(routePattern?.() ?? '', window.location.pathname)
  const key = `${kind}|${where}|${fatal}`
  const now = Date.now()
  if (now - (sent.get(key) ?? 0) < 60_000) return
  sent.set(key, now)
  const message = e instanceof Error ? e.message : String(e ?? '')
  const stack = e instanceof Error ? (e.stack ?? '') : ''
  void api('/api/v1/me/client-errors', { // i18n-ignore: API path
    method: 'POST',
    body: { client: 'web', kind, where, fatal, frame: frameOf(stack), message: message.slice(0, 500), stack: stack.slice(0, 8000) },
  }).catch(() => {})
}

/** A page transition cut short by the next click, or by a hidden tab: the browser says so, and the page is right. */
export function isSkippedTransition(e: unknown): boolean {
  return e instanceof DOMException && ['AbortError', 'InvalidStateError', 'TimeoutError'].includes(e.name) && /transition/i.test(e.message) // i18n-ignore: the browser's words
}

/** Listens to what nothing else caught: uncaught exceptions and rejected promises (warnings: the page goes on). */
export function installClientErrors() {
  if (installed || typeof window === 'undefined') return
  installed = true
  // Vite's own word for a part that could not be fetched: reloading is the answer, not an error.
  window.addEventListener('vite:preloadError', (ev) => { // i18n-ignore: event name
    if (reloadForUpdate()) ev.preventDefault()
  })
  window.addEventListener('error', (ev) => reportClientError(ev.error ?? ev.message, false))
  window.addEventListener('unhandledrejection', (ev) => {
    // A refusal the server already logged on its side is not the page's error.
    const r = ev.reason as { status?: number } | undefined
    if (r && typeof r.status === 'number') return
    if (isSkippedTransition(ev.reason)) return ev.preventDefault()
    reportClientError(ev.reason, false)
  })
}
