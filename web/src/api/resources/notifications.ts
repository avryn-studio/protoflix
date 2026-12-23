import { useSyncExternalStore } from 'react'
import { api } from '../../lib/api'
import { resource } from '../store'

/*
 * What the account hears of without looking (GET /me/notifications, ADR 0034):
 * a kind and its parameters, put into words by NotificationsPanel. What was
 * read is this browser's own, erased with the account's traces.
 */

/** A thing to hear of (Notification in the contract). */
export type ApiNotification = { id: string; kind: string; params: Record<string, string>; at: string }

export const notificationsResource = resource<[], ApiNotification[]>({
  name: 'me.notifications',
  // i18n-ignore: API path
  fetch: async (_, signal) => (await api<{ items: ApiNotification[] }>('/api/v1/me/notifications?limit=50', { signal })).items,
  fresh: 60_000,
  events: { 'notifications.changed': 'signal' },
})

const KEY = 'protoflix.data.notifications.read' // i18n-ignore: storage key
const DAY = 86_400_000
type Read = { before: number; ids: string[] }

let raw: string | null | undefined
let read: Read
const listeners = new Set<() => void>()

/** What was read here; on a first visit, only the last day is still news. */
function current(): Read {
  let now: string | null = null
  try {
    now = localStorage.getItem(KEY)
  } catch {
    /* closed storage: this visit only */
  }
  if (now === raw && read) return read
  raw = now
  try {
    read = now ? (JSON.parse(now) as Read) : { before: Date.now() - DAY, ids: [] }
  } catch {
    read = { before: Date.now() - DAY, ids: [] }
  }
  return read
}

function keep(next: Read) {
  read = next
  raw = JSON.stringify(next)
  try {
    localStorage.setItem(KEY, raw)
  } catch {
    raw = null
  }
  for (const l of listeners) l()
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => listeners.delete(l)
}

export const useRead = () => useSyncExternalStore(subscribe, current)
export const isUnread = (n: ApiNotification, r: Read) => Date.parse(n.at) > r.before && !r.ids.includes(n.id)

export function markRead(id: string) {
  const r = current()
  if (!r.ids.includes(id)) keep({ ...r, ids: [...r.ids, id].slice(-100) })
}

/** Everything up to the latest of these. */
export function markAllRead(list: ApiNotification[]) {
  keep({ before: Math.max(current().before, ...list.map((n) => Date.parse(n.at))), ids: [] })
}
