import { api, ApiError } from '../../lib/api'
import type { ApiJob, ApiLibrary } from '../../lib/serverAdmin'
import type { ApiItem } from '../../lib/library'
import type { components } from '../schema'
import { RELOAD, removeById, resource, upsertById } from '../store'

type TranscodePlacement = components['schemas']['TranscodePlacement']
type TranscodePlacementView = components['schemas']['TranscodePlacementView']

/*
 * Management resources (frontend.md §3.3). Event effects follow what the
 * server publishes, read in its code on 2026-11-06:
 * - jobs.updated carries jobs.ToView(j), the same view as GET /jobs: complete;
 * - libraries.updated carries the library with its real counters (c2f3277),
 *   the same view as GET /libraries: complete. It is not sent when a scan
 *   or an identification adds titles: the end of those jobs reloads the list;
 * - modules.updated carries nothing usable: a signal.
 */

/**
 * jobs.removed: a failure the admin dismissed ({id}), or all of them ({state: 'failed', type}; type '' for
 * every type), so that a second open page drops them too (V2, administration).
 */
export function dropRemovedJobs(list: ApiJob[], payload: unknown): ApiJob[] {
  const p = payload as { id?: string; state?: string; type?: string } | undefined
  if (p?.id) return removeById<ApiJob>()(list, p)
  if (p?.state !== 'failed') return list
  const gone = (j: ApiJob) => (j.state === 'failed' || j.state === 'dead_letter') && (!p.type || j.type === p.type)
  return list.some(gone) ? list.filter((j) => !gone(j)) : list
}

/** Recent jobs, newest first (the queue keeps 200 visible). */
export const jobsResource = resource<[], ApiJob[]>({
  name: 'jobs',
  fetch: (_, signal) => api<{ items: ApiJob[] }>('/api/v1/jobs?limit=200', { signal }).then((p) => p.items), // i18n-ignore: API path
  fresh: 30_000,
  events: { 'jobs.updated': upsertById<ApiJob>(), 'jobs.removed': dropRemovedJobs },
})

/** Scans and the analysis that follows each one, for the libraries' progress. */
const scanTypes = new Set(['library.scan', 'media.analyze', 'books.index']) // i18n-ignore: job types
export const scansResource = resource<[], ApiJob[]>({
  name: 'scans',
  fetch: (_, signal) =>
    Promise.all([
      api<{ items: ApiJob[] }>('/api/v1/jobs?limit=200&type=library.scan', { signal }), // i18n-ignore: API path
      api<{ items: ApiJob[] }>('/api/v1/jobs?limit=200&type=media.analyze', { signal }), // i18n-ignore: API path
      api<{ items: ApiJob[] }>('/api/v1/jobs?limit=200&type=books.index', { signal }), // i18n-ignore: API path
    ]).then((all) => all.flatMap((p) => p.items)),
  fresh: 30_000,
  events: { 'jobs.updated': upsertById<ApiJob>((j) => scanTypes.has(j.type)), 'jobs.removed': dropRemovedJobs },
})

/** Jobs whose end changes what a library holds (its counters). */
const fillingJobs = new Set(['library.scan', 'catalog.identify', 'books.index']) // i18n-ignore: job types
const finished = new Set(['succeeded', 'failed', 'dead_letter', 'cancelled'])

export const librariesResource = resource<[], ApiLibrary[]>({
  name: 'libraries',
  fetch: (_, signal) => api<ApiLibrary[]>('/api/v1/libraries', { signal }),
  fresh: 30_000,
  events: {
    'libraries.updated': upsertById<ApiLibrary>(),
    'libraries.deleted': removeById<ApiLibrary>(),
    // A scan or an identification ended: titles were added, the counters moved.
    'jobs.updated': (list, payload) => {
      const j = payload as Partial<ApiJob> | undefined
      return j?.type && fillingJobs.has(j.type) && j.state && finished.has(j.state) ? RELOAD : list
    },
  },
})

/** The module catalogue, as the admin sees it. */
export type ModuleState = { id: string; state: string }
export const adminModulesResource = resource<[], ModuleState[]>({
  name: 'admin-modules',
  fetch: (_, signal) => api<ModuleState[]>('/api/v1/admin/modules', { signal }),
  fresh: 60_000,
  events: { 'modules.updated': 'signal' },
})

/* ---------- Endpoints that may not exist on an older server ---------- */

/** What a page shows for an endpoint: absent from this server, failed, or its data. */
export type Optional<T> = { state: 'loading' } | { state: 'missing' } | { state: 'failed' } | { state: 'ok'; data: T }

export function optional<T>(snap: { data: T | undefined; error: unknown; status: string }): Optional<T> {
  if (snap.data !== undefined) return { state: 'ok', data: snap.data }
  if (snap.status === 'error') {
    const s = snap.error instanceof ApiError ? snap.error.status : 0
    return { state: s === 404 || s === 405 || s === 501 ? 'missing' : 'failed' }
  }
  return { state: 'loading' }
}

/** Public server identity (version), readable before sign-in. */
export const serverInfoResource = resource<[], { version: string; name?: string; roles?: string[]; setup_required?: boolean; default_locale?: string }>({
  name: 'server-info',
  fetch: (_, signal) => api('/api/v1/server/info', { signal }),
  fresh: 5 * 60_000,
})

/** The machine's measured state (GET /admin/server); no event: read every 30 s while shown. */
export const serverReportResource = resource<[], unknown>({
  name: 'server-report',
  fetch: (_, signal) => api('/api/v1/admin/server', { signal }),
  fresh: 30_000,
  poll: 30_000,
})

/** Accounts, for the console's search (the Users page reads their policies on its own). */
export const accountsResource = resource<[], { id: string; display_name: string; role: string; state?: string }[]>({
  name: 'accounts',
  fetch: (_, signal) => api('/api/v1/accounts', { signal }),
  fresh: 60_000,
})

/* ---------- The catalogue's review queue (lot F6) ---------- */

export type ReviewCandidate = {
  provider: string
  external_id: string
  title: string
  year: number | null
  score: number
  /** Through the server (admin only); missing on candidates recorded before the server had them. */
  poster_url?: string
  overview?: string
}
export type ReviewEntry = { item: ApiItem; candidates: ReviewCandidate[] }

/** Jobs whose end changes what waits for a choice. */
const matchingJobs = new Set(['catalog.identify', 'metadata.match', 'metadata.match_all', 'library.scan']) // i18n-ignore: job types

/** Titles matched below the confidence threshold, with their candidates: nothing applied without the admin. */
export const reviewResource = resource<[], ReviewEntry[]>({
  name: 'catalog-review',
  fetch: (_, signal) => api<{ items: ReviewEntry[] }>('/api/v1/admin/catalog/review', { signal }).then((p) => p.items ?? []),
  fresh: 30_000,
  events: {
    'jobs.updated': (list, payload) => {
      const j = payload as Partial<ApiJob> | undefined
      return j?.type && matchingJobs.has(j.type) && j.state && finished.has(j.state) ? RELOAD : list
    },
  },
})

/* ---------- Jobs by state, paged on the server (lot F6) ---------- */

export type JobsByState = {
  items: ApiJob[]
  /** The next page of each state, null once it is read to its end. */
  cursors: Record<string, string | null>
}

const JOBS_PAGE = 50
const byNewest = (a: ApiJob, b: ApiJob) => Date.parse(b.created_at) - Date.parse(a.created_at)

export async function jobsPage(state: string, cursor?: string | null, signal?: AbortSignal) {
  return api<{ items: ApiJob[]; next_cursor: string | null }>(
    `/api/v1/jobs?state=${encodeURIComponent(state)}&limit=${JOBS_PAGE}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`, // i18n-ignore: API path
    { signal },
  )
}

/**
 * The jobs in some states (comma-separated), each state read by the server
 * and merged newest first: the failures stay visible however many automatic
 * jobs ran since. Read again when a job changes.
 */
export const jobsByStateResource = resource<[string], JobsByState>({
  name: 'jobs-by-state',
  fetch: async ([states], signal) => {
    const list = states.split(',')
    const pages = await Promise.all(list.map((s) => jobsPage(s, null, signal)))
    return {
      items: pages.flatMap((p) => p.items).sort(byNewest),
      cursors: Object.fromEntries(list.map((s, i) => [s, pages[i].next_cursor])),
    }
  },
  fresh: 30_000,
  events: {
    'jobs.updated': 'signal',
    'jobs.removed': (view, payload) => {
      const items = dropRemovedJobs(view.items, payload)
      return items === view.items ? view : { ...view, items }
    },
  },
})

/** The next page of every state that has one, merged into the list. */
export async function moreJobs(view: JobsByState): Promise<JobsByState> {
  const open = Object.entries(view.cursors).filter((e): e is [string, string] => !!e[1])
  const pages = await Promise.all(open.map(([s, c]) => jobsPage(s, c)))
  const seen = new Set(view.items.map((j) => j.id))
  const added = pages.flatMap((p) => p.items).filter((j) => !seen.has(j.id))
  return {
    items: [...view.items, ...added].sort(byNewest),
    cursors: { ...view.cursors, ...Object.fromEntries(open.map(([s], i) => [s, pages[i].next_cursor])) },
  }
}

export type JobAttempt = {
  attempt: number
  worker: string
  started_at: string
  finished_at: string | null
  outcome: '' | 'succeeded' | 'failed' | 'retry' | 'lease_expired' | 'cancelled'
  error: { code: string; message: string; retryable?: boolean } | null
}

export const jobAttemptsResource = resource<[string], JobAttempt[]>({
  name: 'job-attempts',
  fetch: ([id], signal) => api<JobAttempt[]>(`/api/v1/jobs/${encodeURIComponent(id)}/attempts`, { signal }),
  fresh: 10_000,
  events: { 'jobs.updated': 'signal' },
})

/* ---------- Finished plays (GET /admin/sessions/history, /admin/sessions/{id}/events) ---------- */

export type PlayReason = { code: string; track?: string; params?: Record<string, string | number> }

export type FinishedPlay = {
  id: string
  account: { id?: string; display_name?: string }
  device?: string
  client?: string
  item_id: string
  /** The film, or the series for an episode. */
  title: string
  /** A work of someone's own library: `title` is the server's « Contenu privé ». */
  private?: boolean
  parent_id?: string
  episode?: { season?: number; number?: number; title?: string; untitled?: boolean } | null
  mode: 'direct_play' | 'remux' | 'transcode'
  /** The picture kept as it was (only the sound converted); null without picture. Absent from an older server. */
  video_kept?: boolean | null
  end_reason: string
  reasons: PlayReason[]
  encoder?: string | null
  network: 'local' | 'remote'
  position_ms: number
  duration_ms: number
  started_at: string
  ended_at: string
}

export type PlayEvent = {
  at: string
  kind: 'started' | 'playing' | 'paused' | 'buffering' | 'seek' | 'software_fallback' | 'lowered' | 'client_error' | 'ended'
  position_ms: number
  detail?: string
}

/** The latest finished plays, newest first (one page: `limit` of them). */
export const playHistoryResource = resource<[number], { items: FinishedPlay[]; next_cursor: string | null }>({
  name: 'admin.play-history',
  fetch: ([limit], signal) => api(`/api/v1/admin/sessions/history?limit=${limit}`, { signal }), // i18n-ignore: API path
  fresh: 30_000,
  // A play that ends joins the history.
  events: { 'sessions.ended': 'signal' },
})

/** One play's timeline, read when it is opened. */
export const playEventsResource = resource<[string], { items: PlayEvent[] }>({
  name: 'admin.play-events',
  fetch: ([id], signal) => api(`/api/v1/admin/sessions/${encodeURIComponent(id)}/events`, { signal }), // i18n-ignore: API path
  fresh: 300_000,
})

/** How long finished plays are kept: days, or null for no limit. */
export const historySettingsResource = resource<[], { retention_days: number | null }>({
  name: 'admin.history-settings',
  fetch: (_, signal) => api('/api/v1/admin/sessions/history/settings', { signal }), // i18n-ignore: API path
  fresh: 300_000,
})

/** The conversions' settings (GET/PUT /admin/server/transcoding). */
export type TranscodeSettings = {
  hybrid_decode: boolean
  hybrid_available: boolean
  when_too_slow: WhenTooSlow
  /** A conversion all on the card, this far ahead of its player, gives its place back (2 to 30). */
  release_ahead_minutes: number
  /** « Priorité à la lecture »: downloads and heavy tasks give way to what is watched (ADR 0068). */
  playback_first: boolean
}
/** « Jamais de pause »: the planned resolution whatever the wait (the default), or a lower one when the conversion cannot keep up. */
export type WhenTooSlow = 'best_quality' | 'never_pause'

export const transcodeSettingsResource = resource<[], TranscodeSettings>({
  name: 'admin.transcode-settings',
  fetch: (_, signal) => api('/api/v1/admin/server/transcoding', { signal }), // i18n-ignore: API path
  fresh: 60_000,
})

export const transcodeApi = {
  /** Applies to the conversions that start; those running stay as they are. */
  setHybrid: (on: boolean) => api<TranscodeSettings>('/api/v1/admin/server/transcoding', { method: 'PUT', body: { hybrid_decode: on } }), // i18n-ignore: API path
  setWhenTooSlow: (when: WhenTooSlow) => api<TranscodeSettings>('/api/v1/admin/server/transcoding', { method: 'PUT', body: { when_too_slow: when } }), // i18n-ignore: API path
  setPlaybackFirst: (on: boolean) => api<TranscodeSettings>('/api/v1/admin/server/transcoding', { method: 'PUT', body: { playback_first: on } }), // i18n-ignore: API path
  setReleaseAhead: (minutes: number) =>
    api<TranscodeSettings>('/api/v1/admin/server/transcoding', { method: 'PUT', body: { release_ahead_minutes: minutes } }), // i18n-ignore: API path
}

export const historyApi = {
  /** A shorter span removes what is past it at once, for good (say so before). */
  setRetention: (days: number | null) =>
    api<{ retention_days: number | null }>('/api/v1/admin/sessions/history/settings', { method: 'PUT', body: { retention_days: days } }), // i18n-ignore: API path
  /** Every finished play and its timeline, for good. */
  clear: () => api<{ deleted: number }>('/api/v1/admin/sessions/history', { method: 'DELETE', headers: { 'X-Confirm-Delete': 'history' } }), // i18n-ignore: API path and confirmation word
}

/** How long failures stay in the queue (GET/PUT /admin/jobs/settings). */
export type JobSettings = { keep_failed_days: number; default_keep_failed_days: number }

export const jobSettingsResource = resource<[], JobSettings>({
  name: 'admin.job-settings',
  fetch: (_, signal) => api('/api/v1/admin/jobs/settings', { signal }), // i18n-ignore: API path
  fresh: 300_000,
})

export const jobSettingsApi = {
  /** A shorter span sets the older failures aside at once (say so before). */
  setKeepFailed: (days: number) =>
    api<JobSettings & { removed: number }>('/api/v1/admin/jobs/settings', { method: 'PUT', body: { keep_failed_days: days } }), // i18n-ignore: API path
}

/** Transcoding on several cards at once (ADR 0061 § 6): the owner's choices and every chain found, with its load. */
export const transcodePlacementResource = resource<[], TranscodePlacementView>({
  name: 'admin.transcode-placement',
  fetch: (_, signal) => api('/api/v1/admin/transcoding/placement', { signal }), // i18n-ignore: API path
  fresh: 15_000,
})

export type TranscodePolicy = components['schemas']['TranscodePolicy']
export type TranscodePolicyView = components['schemas']['TranscodePolicyView']
export type TranscodeEstimate = components['schemas']['TranscodeEstimate']

/** The power mode of the conversions (ADR 0062): the one in force, the three modes on this machine, the chains. */
export const transcodePolicyResource = resource<[], TranscodePolicyView>({
  name: 'admin.transcode-policy',
  fetch: (_, signal) => api('/api/v1/admin/transcoding/policy', { signal }), // i18n-ignore: API path
  fresh: 15_000,
})

export const transcodePolicyApi = {
  /** A mode by its name takes this machine's values for it; `custom`, every field as sent. */
  save: (p: TranscodePolicy) => api<TranscodePolicyView>('/api/v1/admin/transcoding/policy', { method: 'PUT', body: p }), // i18n-ignore: API path
  /** Measures this machine again ("Remesurer"): the job, one at a time; it waits while someone watches. */
  bench: () => api<{ job_id: string }>('/api/v1/admin/transcoding/bench', { method: 'POST' }), // i18n-ignore: API path
}

export type DeviceRefusals = components['schemas']['DeviceRefusals']

/** What each device took and never showed (ADR 0065): not sent to it again. */
export const deviceRefusalsResource = resource<[], { items: DeviceRefusals[] }>({
  name: 'admin.device-refusals',
  fetch: (_, signal) => api('/api/v1/admin/devices/refusals', { signal }), // i18n-ignore: API path
  fresh: 30_000,
})

export const deviceRefusalsApi = {
  /** The device is sent everything again; a refusal seen again is learnt again. */
  clear: (deviceId: string) => api<void>(`/api/v1/admin/devices/${encodeURIComponent(deviceId)}/refusals`, { method: 'DELETE' }), // i18n-ignore: API path
}

export const transcodePlacementApi = {
  /** Applies from the next conversion; running ones finish on their chain. */
  save: (p: TranscodePlacement) => api<TranscodePlacementView>('/api/v1/admin/transcoding/placement', { method: 'PUT', body: p }), // i18n-ignore: API path
}
