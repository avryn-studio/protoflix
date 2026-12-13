import { useCallback, useEffect, useState } from 'react'
import { api, ApiError } from './api'
import { modules as householdModules, useModules } from './household'
import { useServerSession } from './serverSession'
import { errorText } from '../api/errors'
import { downloadsResource } from '../api/resources/downloads'
import { invalidate, useResourceIf } from '../api/store'
import { formatDate } from '../i18n'

/*
 * Downloads on the real server (ADR 0017): the queue, and the Mega-Debrid
 * account linked by the admin. Pages keep their demo without a server.
 */

export type SearchResult = {
  title: string
  size: number
  seeders: number
  magnet: string
  source: string
  ref?: string
  leechers?: number
  grabs?: number
  published?: string
  kind?: 'movie' | 'series' | 'music' | 'other'
  health?: 'unknown' | 'dead' | 'weak' | 'fair' | 'good'
}
export type SearchAnswer = { results: SearchResult[]; failed?: string[]; more?: boolean }

/** Asks the indexers the administrator added (module search.torznab). */
export const searchDownloads = (query: string, page = 0) => api<SearchAnswer>('/api/v1/downloads/search', { method: 'POST', body: { query, files: true, page } })

/** A torrent given as a file: one of this device, or a search result the server fetches itself. */
export type TorrentFile = { name: string; data?: File; ref?: string }

/** The largest .torrent file the server takes. */
export const MAX_TORRENT_FILE = 700_000

export type DownloadSource =
  | { kind: 'url'; url: string }
  | { kind: 'magnet'; uri: string }
  | { kind: 'torrent_file'; content: string }
  | { kind: 'search_result'; ref: string }

export const torrentSource = async (f: TorrentFile): Promise<DownloadSource> => {
  if (f.ref) return { kind: 'search_result', ref: f.ref }
  const bytes = new Uint8Array(await f.data!.arrayBuffer())
  let text = ''
  for (let i = 0; i < bytes.length; i += 0x8000) text += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return { kind: 'torrent_file', content: btoa(text) }
}

export type ApiDownloadState = 'queued' | 'caching' | 'downloading' | 'paused' | 'extracting' | 'importing' | 'completed' | 'failed'

export type ApiDownload = {
  id: string
  name: string
  source_kind: 'url' | 'magnet' | 'torrent_file' | 'upload'
  route: 'direct' | 'debrid' | 'client'
  state: ApiDownloadState
  cached_ratio: number | null
  progress: number
  bytes_total: number | null
  bytes_done: number
  rate_bps: number
  /** Torrents being fetched: how many peers the module has now; null otherwise. */
  peers?: number | null
  /** Held back for what someone is watching (ADR 0068). */
  slowed?: boolean
  /** The file's server refused more connections: how many it takes at once. */
  source_connections?: number
  /** The debrid provider's name for the link's host. */
  hoster?: string
  /** debrid_host_busy: when this waiting download asks again. */
  retry_at?: string
  eta_ms: number | null
  destination_library_id: string
  destination_auto?: boolean
  owner_id: string
  imported_as?: string
  /** Administrators: the work its file became waits to be identified (in the review queue). */
  identify?: { item_id: string; title: string }
  /** The work its file became in the catalogue, once there, with its picture (a server path); gone: its file was deleted since. */
  work?: { item_id: string; kind: string; title: string; image?: string; gone?: boolean }
  /** Music fetched by the YouTube Music module (ADR 0051). */
  origin?: 'youtube'
  /** What its name says it is, found when it was added (server paths for the pictures); work says better once there. */
  guess?: ApiDownloadGuess
  /** needs_album: what « Quel album ? » proposes, from the tracks' tags and the name. */
  album_hint?: { artist: string; album: string }
  error: { code: string; message: string } | null
  created_at: string
  finished_at: string | null
}

export type ApiDownloadGuess = {
  kind: 'movie' | 'series' | 'album'
  source: 'tmdb' | 'library' | 'musicbrainz'
  title: string
  year?: number
  artist?: string
  image?: string
  backdrop?: string
}

/** How a torrent is fetched when the person says it: direct is the BitTorrent module. */
export type ApiDownloadRoute = 'direct' | 'debrid' | 'client'

export type DebridAccount = {
  provider: 'megadebrid'
  connected: boolean
  account: string | null
  premium_until: string | null
  route_torrents: boolean
  route_hosters: boolean
  last_error: { code: string; message: string } | null
}

/** The debrid provider's file hosts and their state (GET /downloads/hosters), the unavailable first. */
export type DebridHosters = {
  provider: 'megadebrid'
  checked_at: string | null
  hosters: {
    name: string
    domains: string[]
    /** False: the provider's list says it does not serve it; its links go direct. */
    available: boolean
    /** announced: only the list says so; working, refused: seen by this server's downloads; down: the list. */
    state: 'announced' | 'working' | 'refused' | 'down'
    served_at: string | null
    refused_at: string | null
    /** null: the provider does not say. */
    quota: { unlimited: boolean; bytes_per_day: number | null } | null
    /** Bytes this server received from it today (not the rest of the account's use). */
    used_today: number
  }[]
}

export const downloadsApi = {
  list: () => api<ApiDownload[]>('/api/v1/downloads'),
  add: (body: { source: DownloadSource; destination_library_id?: string; destination?: 'auto' | 'private'; route?: ApiDownloadRoute }) =>
    api<ApiDownload>('/api/v1/downloads', { method: 'POST', body }),
  act: (id: string, action: 'pause' | 'resume') => api<ApiDownload>(`/api/v1/downloads/${encodeURIComponent(id)}`, { method: 'PATCH', body: { action } }),
  /** Answers « film or series? » for a download waiting on it (ADR 0036). */
  classify: (id: string, kind: 'movie' | 'series', tmdb = '') =>
    api<ApiDownload>(`/api/v1/downloads/${encodeURIComponent(id)}`, { method: 'PATCH', body: { action: 'classify', kind, tmdb } }), // i18n-ignore: API word
  /** Answers « which album? » (ADR 0036, §3 bis): the music is filed under Artist/Album. */
  classifyAlbum: (id: string, artist: string, album: string) =>
    api<ApiDownload>(`/api/v1/downloads/${encodeURIComponent(id)}`, { method: 'PATCH', body: { action: 'classify', kind: 'music', artist, album } }), // i18n-ignore: API word
  remove: (id: string) => api<void>(`/api/v1/downloads/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  pauseAll: () => api<void>('/api/v1/downloads/pause-all', { method: 'POST' }),
  resumeAll: () => api<void>('/api/v1/downloads/resume-all', { method: 'POST' }),
  debrid: () => api<DebridAccount>('/api/v1/admin/downloads/debrid'),
  hosters: () => api<DebridHosters>('/api/v1/downloads/hosters'),
  connect: (login: string, password: string) =>
    api<DebridAccount>('/api/v1/admin/downloads/debrid/connect', { method: 'POST', body: { provider: 'megadebrid', login, password } }),
  routes: (patch: { route_torrents?: boolean; route_hosters?: boolean }) => api<DebridAccount>('/api/v1/admin/downloads/debrid', { method: 'PUT', body: patch }),
  unlink: () => api<void>('/api/v1/admin/downloads/debrid', { method: 'DELETE' }),
}


export type ServerDownloads = {
  items: ApiDownload[]
  /** Last rates of each download (bytes per second), for its curve. */
  history: Record<string, number[]>
  error: string
  reload: () => void
}

/**
 * The queue on the server, kept current by its events (polled only while
 * the stream is down); null without a server session or before the first read.
 */
export function useServerDownloads(): ServerDownloads | null {
  const session = useServerSession()
  const on = session.state === 'signed_in'
  const snap = useResourceIf(on, downloadsResource)
  if (!on || !snap.data) return null
  return {
    items: snap.data.items,
    history: snap.data.history,
    error: snap.error ? errorText(snap.error, 'downloads') : '',
    reload: () => invalidate(downloadsResource),
  }
}

/** The Mega-Debrid account, for admins on a server; null otherwise. */
/** How often the page asks again: what the downloads see moves; the server itself asks Mega-Debrid at most hourly. */
const HOSTERS_EVERY_MS = 60_000

/** Mega-Debrid's hosts and their state, while the page is open; null until known. */
export function useDebridHosters(enabled: boolean) {
  const [hosters, setHosters] = useState<DebridHosters | null>(null)
  useEffect(() => {
    if (!enabled) return
    let live = true
    const load = () => downloadsApi.hosters().then((h) => live && setHosters(h), () => {})
    void load()
    const id = window.setInterval(load, HOSTERS_EVERY_MS)
    return () => {
      live = false
      window.clearInterval(id)
    }
  }, [enabled])
  return enabled ? hosters : null
}

export function useDebridAccount(enabled: boolean) {
  const [account, setAccount] = useState<DebridAccount | null>(null)
  const [error, setError] = useState('')
  const load = useCallback(() => {
    downloadsApi.debrid().then(setAccount, () => setAccount(null))
  }, [])
  useEffect(() => {
    if (!enabled) return
    void Promise.resolve().then(load)
  }, [enabled, load])
  const run = (p: Promise<unknown>) => {
    setError('')
    return p.then(load, (e) => {
      setError(errorText(e, 'downloads'))
      throw e
    })
  }
  return {
    account: enabled ? account : null,
    error,
    connect: (login: string, password: string) => run(downloadsApi.connect(login, password)),
    routes: (patch: { route_torrents?: boolean; route_hosters?: boolean }) => run(downloadsApi.routes(patch)).catch(() => {}),
    unlink: () => run(downloadsApi.unlink()).catch(() => {}),
  }
}

/** The Mega-Debrid account as the module screens show it, on a server or in the demo. */
export type MegaDebrid = {
  loaded: boolean
  connected: boolean
  account: string
  premiumUntil: string
  routeTorrents: boolean
  routeHosters: boolean
  error: string
  connect: (login: string, password: string) => Promise<void>
  routes: (patch: { route_torrents?: boolean; route_hosters?: boolean }) => void
  unlink: () => void
}

const dateOf = (iso: string | null) => (iso ? formatDate(iso) : '')

export function useMegaDebrid(source: 'server' | 'demo'): MegaDebrid {
  const server = useDebridAccount(source === 'server')
  const demo = useModules()
  if (source === 'server') {
    const a = server.account
    return {
      loaded: a !== null || !!server.error,
      connected: !!a?.connected,
      account: a?.account ?? '',
      premiumUntil: dateOf(a?.premium_until ?? null),
      routeTorrents: a?.route_torrents ?? true,
      routeHosters: a?.route_hosters ?? true,
      // The account's last failure, in our words (Mega-Debrid's own only when it refused something).
      error: server.error || (a?.last_error ? errorText(new ApiError(0, a.last_error.code, a.last_error.message), 'downloads') : ''),
      connect: (login, password) => server.connect(login, password).then(() => {}),
      routes: (p) => void server.routes(p),
      unlink: () => void server.unlink(),
    }
  }
  const d = demo.debrid
  const set = (patch: Partial<typeof d>) => householdModules.set((m) => ({ ...m, debrid: { ...m.debrid, ...patch } }))
  return {
    loaded: true,
    connected: d.connected,
    account: d.account,
    premiumUntil: d.premiumUntil,
    routeTorrents: d.torrents,
    routeHosters: d.hosters,
    error: '',
    // The demo pretends: a short wait, then the account is linked.
    connect: (login) => new Promise((ok) => window.setTimeout(() => (set({ connected: true, account: login, premiumUntil: formatDate(new Date(2027, 2, 12)) }), ok()), 900)),
    routes: (p) => set({ ...(p.route_torrents !== undefined && { torrents: p.route_torrents }), ...(p.route_hosters !== undefined && { hosters: p.route_hosters }) }),
    unlink: () => set({ connected: false, account: '', premiumUntil: '' }),
  }
}
