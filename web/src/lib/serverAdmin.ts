import { useResource } from '../api/store'
import { jobsResource, librariesResource, scansResource } from '../api/resources/admin'
import { api } from './api'
import { t } from '../i18n'

/*
 * Server administration API: libraries (lot 2a/2b) and the durable job
 * queue. Shapes follow api/openapi.yaml. Hooks return null while the
 * server does not answer (front-end alone, demo session): pages then keep
 * their demo data.
 */

export type ApiSourceState = 'online' | 'unavailable' | 'permission_denied' | 'io_error'

export type ApiSource = {
  id: string
  path: string
  state: ApiSourceState
  state_since?: string
  state_detail?: string
  filesystem?: string
  /** The kind of disk (ADR 0029): the server reads ahead on the slow ones. */
  disk?: 'ssd' | 'hdd' | 'usb' | 'network' | 'unknown'
  last_seen_online_at?: string | null
  last_full_scan_at?: string | null
}

export type ApiLibrary = {
  id: string
  name: string
  kind: 'movies' | 'series' | 'music' | 'books' | 'personal' | 'private'
  item_count: number
  /** Accounts allowed to download may add files here (closed by default). */
  accepts_downloads?: boolean
  admin?: {
    /** The library makes seek-bar images (off by default: each file is read once in full). */
    previews_enabled?: boolean
    file_count: number
    size_bytes: number
    pending_matches?: number
    last_scan_at?: string
    sources: ApiSource[]
  }
}

export type FolderEntry = {
  name: string
  path: string
  /** Cannot become a source (a whole drive, a source's parent, a system area…). */
  refused: boolean
  reason?: string
  /** Stable reason (FolderReason in the contract). */
  reason_code?: string
  /** Can be opened in the picker. */
  browsable: boolean
  /** Media files found at its first level; absent when not counted. */
  media_hint?: number
  /** media_hint is a floor: "500+". */
  hint_capped?: boolean
  /** A starting point that is a mounted disk or share, with its name and size (V2). */
  disk?: { label: string; total_bytes: number; free_bytes: number; network?: boolean; system?: boolean }
}

export type FolderListing = {
  /** Empty for the starting points. */
  path: string
  parent: string | null
  current: FolderEntry | null
  entries: FolderEntry[]
  truncated: boolean
  /** Why this folder cannot be removed; absent when it can. */
  remove_problem?: string
} & WriteState

/** Whether the server may write in a folder, and how to open it when it may not. */
export type WriteState = {
  write_problem?: 'read_only' | 'denied' | null
  write_docker?: boolean
  write_account?: string
  /** One shell line that opens the folder. */
  write_fix?: string
}

export type PathTest = {
  path: string
  usable: boolean
  problem: string | null
  problem_code?: string | null
  state: ApiSourceState | null
  entries_sampled: number
  filesystem: string | null
} & WriteState

export type ApiJobState = 'queued' | 'running' | 'succeeded' | 'retry_wait' | 'failed' | 'cancelled' | 'dead_letter'

export type ApiJob = {
  id: string
  type: string
  /** The server's label, in its language (French): shown only when label_key is absent or unknown. */
  label: string
  /** What the job is, to say in the client's language (lib/jobLabel.ts). */
  label_key?: string
  /** What the label names: `path`, `library` or `name`. */
  label_params?: Record<string, string>
  state: ApiJobState
  attempts: number
  max_attempts: number
  progress?: number | null
  created_at: string
  run_at: string
  started_at?: string | null
  finished_at?: string | null
  duration_ms?: number | null
  error?: { code: string; message: string; retryable?: boolean } | null
  cancelling?: boolean
  /** It runs, and waits while someone is watching (ADR 0068). */
  held?: boolean
  /** What the job works on (scans and analyses: a source of a library); null for global jobs. */
  subject?: { kind: 'source'; id: string; library_id: string } | null
}

const lib = (id: string) => `/api/v1/libraries/${encodeURIComponent(id)}`

export const librariesApi = {
  list: () => api<ApiLibrary[]>('/api/v1/libraries'),
  create: (body: { name: string; kind: string; paths: string[] }) => api<ApiLibrary>('/api/v1/libraries', { method: 'POST', body }),
  rename: (id: string, name: string) => api<ApiLibrary>(lib(id), { method: 'PATCH', body: { name } }),
  /** Whether accounts allowed to download may add files to it (admins always can). */
  acceptDownloads: (id: string, on: boolean) => api<ApiLibrary>(lib(id), { method: 'PATCH', body: { accepts_downloads: on } }),
  /** Seek-bar images for its videos: made once per file, in the background. */
  previews: (id: string, on: boolean) => api<ApiLibrary>(lib(id), { method: 'PATCH', body: { previews_enabled: on } }),
  remove: (id: string) => api<void>(lib(id), { method: 'DELETE', headers: { 'X-Confirm-Delete': id } }),
  addSource: (id: string, path: string) => api<ApiLibrary>(`${lib(id)}/sources`, { method: 'POST', body: { path } }),
  removeSource: (id: string, sourceId: string) =>
    api<void>(`${lib(id)}/sources/${encodeURIComponent(sourceId)}`, { method: 'DELETE', headers: { 'X-Confirm-Delete': sourceId } }),
  /** Folders the server can see; no path lists the roots (drives, mounts). */
  browse: (path: string, signal?: AbortSignal) =>
    api<FolderListing>(`/api/v1/libraries/browse${path ? `?path=${encodeURIComponent(path)}` : ''}`, { signal }),
  /** Makes a folder and gives its path. */
  makeFolder: (parent: string, name: string) => api<{ path: string }>('/api/v1/libraries/folders', { method: 'POST', body: { parent, name } }),
  /** Removes an empty folder: never a file. */
  // i18n-ignore: API path
  removeFolder: (path: string) => api<void>(`/api/v1/libraries/folders?path=${encodeURIComponent(path)}`, { method: 'DELETE' }),
  testPath: (path: string, signal?: AbortSignal) => api<PathTest>('/api/v1/libraries/test-path', { method: 'POST', body: { path }, signal }),
  scan: (id: string, kind: 'incremental' | 'full', force = false) =>
    api<{ job_ids: string[] }>(`${lib(id)}/scan`, { method: 'POST', body: { kind, force } }),
}

export const jobsApi = {
  // i18n-ignore: API path
  list: (params = '') => api<{ items: ApiJob[]; next_cursor: string | null }>(`/api/v1/jobs?limit=200${params}`),
  retry: (id: string) => api<ApiJob>(`/api/v1/jobs/${encodeURIComponent(id)}/retry`, { method: 'POST' }),
  cancel: (id: string) => api<ApiJob>(`/api/v1/jobs/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
  /** A failure nobody will retry, set aside (revue V1 5.4): 409 if the job has not failed. */
  remove: (id: string) => api<void>(`/api/v1/jobs/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** Every failure kept (failed and dead_letter) set aside at once. */
  clearFailed: () => api<{ deleted: number }>('/api/v1/jobs?state=failed', { method: 'DELETE', headers: { 'X-Confirm-Delete': 'failed' } }), // i18n-ignore: API path and confirmation word
}

/*
 * Libraries and jobs come from the data layer (api/store.ts): one read shared
 * by every page, kept fresh by the server's events. null: no server answered
 * (front-end alone, demo session); pages then keep their demo data.
 */

export function useServerLibraries() {
  const libs = useResource(librariesResource)
  const scans = useResource(scansResource)
  return {
    libraries: libs.data ?? null,
    scans: scans.data ?? [],
    reload: () => {
      void libs.refresh()
      void scans.refresh()
    },
  }
}

export function useServerJobs() {
  const jobs = useResource(jobsResource)
  return { jobs: jobs.data ?? null, reload: () => void jobs.refresh() }
}

/** Jobs the server schedules itself: hidden by default on the Tasks screen. */
// i18n-ignore: job types
export const recurringTypes = new Set(['library.probe_sources', 'library.scan_all', 'metadata.match_all', 'maintenance.purge_jobs', 'livetv.channels_refresh', 'livetv.epg_refresh', 'quality.check', 'guardian.disks', 'guardian.checksum', 'music.loudness', 'downloads.follows'])

/** Why a scan stopped on purpose, said for the admin (by server code), read when used. */
export const scanAbort: Record<string, string> = new Proxy({} as Record<string, string>, {
  get: (_, code) => (typeof code === 'string' ? t.manage.scanAbort[code] : undefined),
})

/** An endpoint that may not exist on this server yet: said so, never invented (see api/resources/admin.ts). */
export type { Optional as Probe } from '../api/resources/admin'
