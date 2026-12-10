/*
 * When the window that offers a server update (UpdatePrompt) may open again:
 * « Plus tard » holds a day on this device, for that version only.
 */

const KEY = 'protoflix.update-later' // i18n-ignore: storage key
const DAY = 86_400_000

/** Whether this version was put off less than a day ago here. */
export function putOffUpdate(version: string, now = Date.now()): boolean {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? 'null') as { version: string; at: number } | null
    return !!v && v.version === version && now - v.at < DAY
  } catch {
    return false
  }
}

/** « Plus tard » for this version. */
export function putOffUpdateNow(version: string, now = Date.now()) {
  try {
    localStorage.setItem(KEY, JSON.stringify({ version, at: now }))
  } catch {
    // Private browsing: it asks again at the next visit.
  }
}
