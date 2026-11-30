/*
 * What a signed-in account leaves in this browser (audit V1, zone 7): the
 * server's answers kept for a quick start, the files being sent (their local
 * names), the YouTube links already got, playback choices, invitation
 * addresses. On a shared browser, the next person must not read them: they
 * belong to one account, and go when another signs in, or when it signs out.
 * The browser's own settings stay (language, what it can play, the demo's
 * state), and so do a few flags without content (a tip set aside).
 */

type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem' | 'key' | 'length'>

/** Whose traces these are: the account last signed in here. */
const OWNER = 'protoflix.owner' // i18n-ignore: storage key

/** The keys that belong to an account. */
const OF_ACCOUNT = ['protoflix.data.', 'protoflix.drops', 'protoflix.ytmusic.', 'protoflix.playback.', 'protoflix.links.'] // i18n-ignore: storage keys

const left = new Set<() => void>()

/** Called when an account's traces go: what a module holds in memory for it goes too. */
export function onAccountLeft(fn: () => void): () => void {
  left.add(fn)
  return () => left.delete(fn)
}

const browserStore = (): Store | undefined => (typeof localStorage === 'undefined' ? undefined : localStorage)

/** Erases what an account left in this browser. */
export function forgetAccountTraces(storage: Store | undefined = browserStore()) {
  if (!storage) return
  try {
    const gone: string[] = []
    for (let i = 0; i < storage.length; i++) {
      const k = storage.key(i)
      if (k && OF_ACCOUNT.some((p) => k.startsWith(p))) gone.push(k)
    }
    for (const k of gone) storage.removeItem(k)
    storage.removeItem(OWNER)
  } catch {
    /* closed storage: nothing was kept either */
  }
}

/**
 * The account signed in now (null: signed out). Another one than the
 * traces' owner, or none: they are erased first. Says whether they were.
 */
export function followAccount(id: string | null, storage: Store | undefined = browserStore()): boolean {
  if (!storage) return false
  let owner: string | null
  try {
    owner = storage.getItem(OWNER)
  } catch {
    return false
  }
  if (id !== null && owner === id) return false
  // Traces from before this rule have no owner: erased once, whoever comes.
  forgetAccountTraces(storage)
  for (const fn of left) fn()
  try {
    if (id !== null) storage.setItem(OWNER, id)
  } catch {
    /* full: erased all the same */
  }
  return true
}
