import { onStream } from '../api/store'
import type { StreamState } from '../api/store'
import { api } from './api'

/*
 * The interface comes in the same package as the server (ADR 0027): once the
 * server runs another version, this page is the old interface talking to a
 * new API. Each time the event stream comes back (the server restarted), and
 * each time the tab is shown again, the version is read; a new one reloads
 * the page, which brings the matching interface.
 */

let known: string | undefined
let last: StreamState = 'off'
let started = false

async function look(read: () => Promise<string>, reload: () => void) {
  const v = await read().catch(() => undefined)
  if (!v) return
  if (known === undefined) known = v
  else if (v !== known) reload()
}

const readVersion = () => api<{ version: string }>('/api/v1/server/info').then((r) => r.version) // i18n-ignore: API path

type Options = {
  read?: () => Promise<string>
  reload?: () => void
  /** The stream's state changes (injected by tests). */
  subscribe?: (fn: (s: StreamState) => void) => () => void
}

/** Started once, at boot. Reads nothing until the stream opens (a signed-in account on a real server). */
export function startVersionWatch({ read = readVersion, reload = () => location.reload(), subscribe = onStream }: Options = {}) {
  if (started) return
  started = true
  subscribe((s) => {
    // Back after a cut, or first opened: read the version (the first read is the reference).
    if (s === 'connected' && last !== 'connected') void look(read, reload)
    last = s
  })
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible' && known !== undefined) void look(read, reload)
    })
  }
}

/** Tests only. */
export function resetVersionWatch() {
  known = undefined
  last = 'off'
  started = false
}
