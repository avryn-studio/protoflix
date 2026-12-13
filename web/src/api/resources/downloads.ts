import { api } from '../../lib/api'
import type { ApiDownload } from '../../lib/downloads'
import type { ApiJob } from '../../lib/serverAdmin'
import { peek, RELOAD, resource } from '../store'
import type { Resource } from '../store'

/*
 * The download queue (frontend.md §3.3, lot F5). The server publishes
 * `downloads.updated` with the complete view (ToView, the same as GET) on
 * every saved change, progress included, and `downloads.deleted` with the
 * id: applied in place, no reading again. Polled only while the stream is
 * down. Each download keeps its last rates (bytes per second) for its curve.
 */

export type DownloadsView = {
  items: ApiDownload[]
  /** Last rates of each download, oldest first (24 at most). */
  history: Record<string, number[]>
}

const RATES = 24

/** The room left where each library's downloads go, by library; read again when one is filed. */
export const spaceResource: Resource<[], Record<string, number>> = resource<[], Record<string, number>>({
  name: 'downloads-space',
  fetch: async (_, signal) => {
    const rooms = await api<{ library_id: string; free_bytes: number }[]>('/api/v1/downloads/space', { signal })
    return Object.fromEntries(rooms.map((r) => [r.library_id, r.free_bytes]))
  },
  fresh: 30_000,
  events: {
    'downloads.updated': (view, payload) => ((payload as ApiDownload)?.state === 'completed' ? RELOAD : view),
  },
})

/** Jobs whose end may change which downloads wait for their work to be identified. */
const identifyingJobs = new Set(['catalog.identify', 'metadata.match', 'metadata.match_all', 'library.scan']) // i18n-ignore: job types
const ended = new Set(['succeeded', 'failed', 'dead_letter', 'cancelled'])

/** The rates after a new view of one download: kept while it downloads. */
const nextRates = (prev: number[] | undefined, d: ApiDownload) => (d.state === 'downloading' || d.state === 'extracting' ? [...(prev ?? []).slice(-(RATES - 1)), d.rate_bps] : (prev ?? []))

export const downloadsResource: Resource<[], DownloadsView> = resource<[], DownloadsView>({
  name: 'downloads',
  fetch: async (_, signal): Promise<DownloadsView> => {
    const items = await api<ApiDownload[]>('/api/v1/downloads', { signal })
    const before: Record<string, number[]> = peek(downloadsResource)?.history ?? {}
    return { items, history: Object.fromEntries(items.map((d) => [d.id, nextRates(before[d.id], d)])) }
  },
  fresh: 5_000,
  poll: 1_500,
  events: {
    // The work a file became is identified after it arrives: read again (the event's view does not say it).
    'jobs.updated': (view, payload) => {
      const j = payload as Partial<ApiJob> | undefined
      return j?.type && identifyingJobs.has(j.type) && j.state && ended.has(j.state) ? RELOAD : view
    },
    'downloads.updated': (view, payload) => {
      const d = payload as ApiDownload
      if (!d?.id) return view
      const at = view.items.findIndex((x) => x.id === d.id)
      // The event's view never says what waits to be identified, nor the work: what the list said stays.
      const was = at < 0 ? undefined : view.items[at]
      const next = { ...d, identify: d.identify ?? was?.identify, work: d.work ?? (d.state === 'failed' ? undefined : was?.work) }
      // A new one goes first: the queue shows the latest addition on top.
      const items = at < 0 ? [next, ...view.items] : view.items.map((x, i) => (i === at ? next : x))
      return { items, history: { ...view.history, [d.id]: nextRates(view.history[d.id], next) } }
    },
    'downloads.deleted': (view, payload) => {
      const id = (payload as { id?: string })?.id
      if (!id) return view
      const history = { ...view.history }
      delete history[id]
      return { items: view.items.filter((x) => x.id !== id), history }
    },
  },
})
