/*
 * A page opened before an update still runs the old interface. The parts it
 * has not fetched yet (a page, the menu's module entries) are gone from the
 * server: fetching one fails. That is not a bug of the page but a new version
 * waiting: the page reloads, once, and comes back with it. The version watch
 * (versionWatch.ts) does not always catch the update first: a page signed out
 * at the time takes the new version for its own.
 */

const KEY = 'protoflix.reloaded-for-update' // i18n-ignore: storage key
/** Twice within this time is not an update but a part missing for good: the error shows. */
const AGAIN_MS = 30_000

/** A script part of the site that could not be fetched, as Chromium, Firefox and Safari say it. */
export function isStaleChunk(e: unknown): boolean {
  const m = e instanceof Error ? e.message : typeof e === 'string' ? e : ''
  return /dynamically imported module|Importing a module script failed|module script.*MIME type/i.test(m) // i18n-ignore: browser messages
}

/** Reloads the page, unless it just did; says whether it does. */
export function reloadForUpdate(storage: Pick<Storage, 'getItem' | 'setItem'> = sessionStorage, reload = () => location.reload(), now = Date.now()): boolean {
  try {
    if (now - Number(storage.getItem(KEY) ?? 0) < AGAIN_MS) return false
    storage.setItem(KEY, String(now))
  } catch {
    return false
  }
  reload()
  return true
}
