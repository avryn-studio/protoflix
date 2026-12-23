import { api } from '../../lib/api'
import type { ApiItem } from '../../lib/library'
import { resource } from '../store'

/*
 * What belongs to the signed-in account (frontend.md §3.6): its list, what
 * to resume, what it watched. The server publishes no event for these (read
 * in its code on 2026-11-06): they age out (`fresh`) and are read again
 * when shown, when the tab comes back, and after the account's own changes.
 */

type Page<T> = { items: T[]; next_cursor: string | null }

/** An entry of "Reprendre" (ResumeEntry). An episode carries its series in `parent_id`. */
export type ApiResume = {
  item: ApiItem
  parent_id?: string
  parent_title?: string
  season_number?: number
  position_ms: number
  duration_ms: number
  updated_at: string
  /** The episode after the one just finished, not a playback in progress. */
  up_next: boolean
}

/** A title watched to the end (HistoryEntry); a title seen twice is there twice. */
export type ApiHistoryEntry = {
  /** This viewing (hst_…), for DELETE /me/history/{id}. */
  id: string
  item: ApiItem
  parent_id?: string
  parent_title?: string
  season_number?: number
  watched_at: string
}

/** My list, the latest addition first. A few hundred titles at most: read whole. */
export const myListResource = resource<[], ApiItem[]>({
  name: 'me.list',
  fetch: async (_, signal) => {
    const out: ApiItem[] = []
    let cursor: string | null = null
    for (let i = 0; i < 10; i++) {
      // i18n-ignore: API path
      const page: Page<ApiItem> = await api<Page<ApiItem>>(`/api/v1/me/list?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`, { signal })
      out.push(...page.items)
      cursor = page.next_cursor
      if (!cursor) break
    }
    return out
  },
  fresh: 30_000,
  // What a library lists changed (scan, identification, correction, source offline…): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

/** Another account of this server, as everyone sees it (AdvicePerson). */
export type AdvicePerson = { id: string; display_name: string; color: string }

/** A title someone of this server advises (Advice). */
export type ApiAdvice = { id: string; item: ApiItem; from: AdvicePerson; note: string; sent_at: string }

/** What others advise this account, the latest first; only what it may see. */
export const adviceResource = resource<[], ApiAdvice[]>({
  name: 'me.advice',
  fetch: async (_, signal) => (await api<{ items: ApiAdvice[] }>('/api/v1/me/advice', { signal })).items,
  fresh: 30_000,
  events: { 'advice.changed': 'signal', 'catalog.changed': 'signal' },
})

/** Whom a title can be advised to: nobody for one of the private space, or alone on the server. */
export const advicePeopleResource = resource<[string], AdvicePerson[]>({
  name: 'me.advice.people',
  // i18n-ignore: API path
  fetch: async ([itemId], signal) => (await api<{ items: AdvicePerson[] }>(`/api/v1/me/advice/people?item_id=${encodeURIComponent(itemId)}`, { signal })).items,
  fresh: 5 * 60_000,
})

/** What to watch next, the most recent activity first (series episodes included). */
export const continueResource = resource<[], ApiResume[]>({
  name: 'me.continue',
  // i18n-ignore: API path
  fetch: (_, signal) => api<ApiResume[]>('/api/v1/me/continue?limit=20', { signal }),
  fresh: 30_000,
  // What a library lists changed (scan, identification, correction, source offline…): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

export const HISTORY_PAGE = 50

/** The first page of the history; more pages are appended to it (see HistoryPage). */
export const historyResource = resource<[], Page<ApiHistoryEntry>>({
  name: 'me.history',
  // i18n-ignore: API path
  fetch: (_, signal) => api<Page<ApiHistoryEntry>>(`/api/v1/me/history?limit=${HISTORY_PAGE}`, { signal }),
  fresh: 60_000,
})

export const historyPage = (cursor: string) =>
  // i18n-ignore: API path
  api<Page<ApiHistoryEntry>>(`/api/v1/me/history?limit=${HISTORY_PAGE}&cursor=${encodeURIComponent(cursor)}`)
