import { useEffect } from 'react'
import { myListResource } from '../api/resources/me'
import { errorText } from '../api/errors'
import { at, invalidate, mutate, useResourceIf } from '../api/store'
import { toast } from '../design/primitives/toast'
import { api, ApiError } from './api'
import { isServerId, useOnServer } from './library'
import type { ApiItem } from './library'
import { persisted } from './store'
import { getLocale, t } from '../i18n'

/* ---------- Ma liste ---------- */

/*
 * Two homes (frontend.md §3.6): on a server, the account's list (/me/list),
 * the same in every browser; in the demo, this browser's. useMyList() is
 * the same for both, so the + buttons do not care which.
 */

export type ListEntry = { id: string; addedAt: number }

const DAY = 86_400_000
const LIST_KEY = 'protoflix.list' // i18n-ignore: storage key
// A first visit starts with a few titles, so the page shows what it's for.
const seed: ListEntry[] = [
  { id: 'm_dune2', addedAt: Date.now() - 1 * DAY },
  { id: 'm_severance', addedAt: Date.now() - 3 * DAY },
  { id: 'b_1', addedAt: Date.now() - 5 * DAY },
  { id: 'm_arcane', addedAt: Date.now() - 9 * DAY },
  { id: 'b_4', addedAt: Date.now() - 14 * DAY },
]

/** The demo's list (and, until it moves to the server, the list kept by this browser). */
export const myList = persisted<ListEntry[]>(LIST_KEY, seed)

export type MyList = {
  /** Server: the account's titles, latest addition first; demo: none (see `entries`). */
  items: ApiItem[]
  entries: ListEntry[]
  count: number
  ready: boolean
  has: (id: string) => boolean
  /** `item`, when the caller has it, shows the addition at once. */
  add: (id: string, item?: ApiItem) => Promise<void>
  remove: (id: string) => Promise<void>
  toggle: (id: string, item?: ApiItem) => Promise<void>
}

const listTarget = at(myListResource)

function addToServer(id: string, item?: ApiItem) {
  const stub: ApiItem = item ?? { id, kind: 'movie', title: '', availability: 'available' }
  return mutate(() => api<void>(`/api/v1/me/list/${encodeURIComponent(id)}`, { method: 'PUT' }), {
    optimistic: [{ target: listTarget, update: (l) => [stub, ...(l as ApiItem[]).filter((x) => x.id !== id)] }],
    invalidate: [listTarget],
  })
}

function removeFromServer(id: string) {
  return mutate(() => api<void>(`/api/v1/me/list/${encodeURIComponent(id)}`, { method: 'DELETE' }), {
    optimistic: [{ target: listTarget, update: (l) => (l as ApiItem[]).filter((x) => x.id !== id) }],
  })
}

const failed = (e: unknown) => {
  toast(errorText(e, 'general'))
}

/*
 * The list this browser kept before the server had one: its server titles
 * are added to the account once (a title it cannot see, 404, or that is not
 * a whole work, 422, is left out), then the browser's copy is dropped. A
 * network failure keeps it for the next visit.
 */
let migrating = false
async function migrateLocalList() {
  const local = myList.get().filter((e) => isServerId(e.id))
  if (migrating || local.length === 0) return
  migrating = true
  try {
    // Oldest first, so the list keeps its order (the server puts the last addition on top).
    for (const e of [...local].sort((a, b) => a.addedAt - b.addedAt)) {
      try {
        await api<void>(`/api/v1/me/list/${encodeURIComponent(e.id)}`, { method: 'PUT' })
      } catch (err) {
        if (!(err instanceof ApiError) || (err.status !== 404 && err.status !== 422)) throw err
      }
    }
    myList.set([])
    localStorage.removeItem(LIST_KEY)
    invalidate(myListResource)
  } catch {
    // Kept for the next visit.
  } finally {
    migrating = false
  }
}

export function useMyList(): MyList {
  const onServer = useOnServer()
  const local = myList.use()
  const snap = useResourceIf(onServer, myListResource)
  useEffect(() => {
    if (onServer) void migrateLocalList()
  }, [onServer])

  if (onServer) {
    const items = snap.data ?? []
    const has = (id: string) => items.some((x) => x.id === id)
    return {
      items,
      entries: [],
      count: items.length,
      ready: snap.status === 'ready',
      has,
      add: (id, item) => addToServer(id, item).catch(failed),
      remove: (id) => removeFromServer(id).catch(failed),
      toggle: (id, item) => (has(id) ? removeFromServer(id) : addToServer(id, item)).catch(failed),
    }
  }
  const has = (id: string) => local.some((e) => e.id === id)
  const add = async (id: string) => myList.set((l) => (l.some((e) => e.id === id) ? l : [{ id, addedAt: Date.now() }, ...l]))
  const remove = async (id: string) => myList.set((l) => l.filter((e) => e.id !== id))
  return {
    items: [],
    entries: local,
    count: local.length,
    ready: true,
    has,
    add,
    remove,
    toggle: (id) => (has(id) ? remove(id) : add(id)),
  }
}

/* ---------- Viewing preferences ---------- */

export type Prefs = {
  /** 'original' plays the version the title was made in. */
  audio: 'original' | 'fr' | 'en'
  subtitles: 'auto' | 'fr' | 'en' | 'off'
  /** Quality when watching away from home. */
  remoteQuality: 'original' | '1080-20' | '1080-8' | '720-4'
  autoplayNext: boolean
  skipIntro: boolean
  subSize: 's' | 'm' | 'l'
  subBackground: boolean
  /** Interface language of the demo (a server account keeps its own: me.locale). */
  language: 'fr' | 'en'
  /** YouTube trailers: asked each time until the viewer allows them. */
  trailers: 'ask' | 'allow'
  /** Muted trailer behind the title, from local trailer files only. */
  heroTrailer: boolean
}

// i18n-ignore: storage key
export const prefs = persisted<Prefs>('protoflix.prefs', {
  audio: 'original',
  subtitles: 'fr',
  remoteQuality: '1080-8',
  autoplayNext: true,
  skipIntro: false,
  subSize: 'm',
  subBackground: false,
  // The demo's first language: the one last shown here, else the browser's (locale.ts).
  language: getLocale(),
  trailers: 'ask',
  heroTrailer: true,
})

export const usePrefs = () => prefs.use()
export const setPref = <K extends keyof Prefs>(key: K, value: Prefs[K]) => prefs.set((p) => ({ ...p, [key]: value }))

/** « Version originale », « Français »… in the language shown. */
export const audioLabel = (audio: Prefs['audio']): string => t.account.prefs.audio[audio]
export const subtitleLabel = (subtitles: Prefs['subtitles']): string => t.account.prefs.subtitles[subtitles]
