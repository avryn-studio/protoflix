import type { components } from '../api/schema'
import type { Album } from '../data/music'
import { onAccountLeft } from './accountTraces'
import { api, ApiError, csrfToken } from './api'

/*
 * The server's music queue (ADR 0057, lot 2): one queue per device of the
 * account, kept by the server, which decides what follows (the context, then
 * the radio « mêmes goûts » when autoplay allows it). The web plays one song
 * at a time, moves on at once from what it holds, and tells the server what it
 * played; the server's answer prevails. Like the TV (MusicPlayback.kt).
 */

type S = components['schemas']
export type Queue = S['MusicQueue']
export type QueueItem = S['MusicQueueItem']
export type QueueKind = S['MusicQueueContext']['kind']
export type Repeat = Queue['settings']['repeat']
export type Song = { video_id: string; title: string; artist: string; album?: string; duration_ms?: number; image?: string }
/**
 * The library track to load before the song playing ends (lot 4): the
 * queue's next one, else the album's; none when a song repeats, or when the
 * next is a passing song of YouTube (it is brought by the server).
 */
export function nextToPrepare(queue: Queue | null, album: Album | null, index: number): string | undefined {
  if (queue) {
    if (queue.settings.repeat === 'one' || !queue.current) return undefined
    const { next } = stepFrom(queue, queue.current)
    return next && next.source === 'library' && next.track_id && !next.unavailable ? next.track_id : undefined
  }
  if (!album?.server) return undefined
  for (let j = index + 1; j < album.tracks.length; j++) {
    const t = album.tracks[j]
    if (t.available === false) continue
    return t.id
  }
  return undefined
}

/** ReplayGain of a library song, in dB (lot 4): served with the track, not yet in the generated schema. */
export type Gain = { track_db?: number; album_db?: number }
export const gainOf = (x: { replaygain?: Gain } | object | undefined) => (x && 'replaygain' in x ? x.replaygain : undefined)

/**
 * What the volume is multiplied by for a gain: never above 1 (the browser's
 * volume cannot amplify, and a louder song would clip), 1 without a gain.
 */
export function gainFactor(db: number | undefined): number {
  if (db === undefined || !Number.isFinite(db)) return 1
  return Math.min(1, Math.pow(10, db / 20))
}

/** A queue of one of the account's devices (GET /music/queues). */
export type DeviceQueue = {
  device_id: string
  device_name?: string
  this_device?: boolean
  current?: QueueItem | null
  position_ms?: number
  context?: Queue['context']
  version?: number
  updated_at?: string
}

/** What « Reprendre la musique » offers: the latest queue of another device with a song to resume. */
export function resumable(items: DeviceQueue[]): DeviceQueue | undefined {
  return items.find((x) => !x.this_device && x.current && !x.current.unavailable)
}

export type Report = { item_id: string; reason: 'ended' | 'skipped' | 'previous' | 'jump'; played_ms: number; at: string; next_item_id?: string }

const base = '/api/v1/music/queue' // i18n-ignore: API path

/** Whether this server keeps queues for this account: asked once, false on an older server or a child account. */
let keeps: boolean | undefined
export function forgetQueueSupport() {
  keeps = undefined
}
// Another account: a child's answer is not its parent's.
onAccountLeft(forgetQueueSupport)

async function keepsQueues() {
  if (keeps !== undefined) return keeps
  try {
    // A queue, or 204 when this device has none yet: the server keeps them.
    await api<Queue | undefined>(`${base}?limit=1`)
    keeps = true
  } catch (e) {
    // Signed out: that says nothing of the server, nor of who signs in next on this page.
    if (e instanceof ApiError && e.status === 401) return false
    // A server from before ADR 0057 has no such route; a child account has no music player of its own.
    if (e instanceof ApiError && e.status >= 400 && e.status < 500) keeps = false
    else return false // the network or the server failed: asked again next time
  }
  return keeps
}

const song = (s: Song) => ({
  video_id: s.video_id,
  title: s.title.slice(0, 300),
  artist: s.artist.slice(0, 300),
  ...(s.album ? { album: s.album.slice(0, 300) } : {}),
  ...(s.duration_ms ? { duration_ms: Math.round(s.duration_ms) } : {}),
  ...(s.image?.startsWith('https://') ? { image: s.image } : {}),
})

/**
 * An edit of the queue as it was at `version` (If-Match): a queue changed
 * meanwhile answers 409 with the queue as it now is, which is returned as is,
 * the edit not made: what is shown is then true again, and the listener can
 * do it once more.
 */
async function edit(version: number, path: string, method: string, body?: unknown): Promise<Queue> {
  try {
    return await api<Queue>(path, { method, body, headers: { 'If-Match': `"q${version}"` } })
  } catch (e) {
    const queue = e instanceof ApiError && e.status === 409 ? (e.body.queue as Queue | undefined) : undefined
    if (queue) return queue
    throw e
  }
}

export const queueApi = {
  keeps: keepsQueues,
  /** This device's queue; undefined when it has none (204). */
  get: () => api<Queue | undefined>(`${base}?limit=30`),
  /** Starts music on this device, replacing its queue; null when the server keeps none. */
  async start(kind: QueueKind, id: string, opts: { start?: string; song?: Song; shuffle?: boolean } = {}): Promise<Queue | null> {
    if (!(await keepsQueues())) return null
    return api<Queue>(base, {
      method: 'POST',
      body: { context: { kind, id, ...(opts.song ? { song: song(opts.song) } : {}) }, ...(opts.start ? { start: opts.start } : {}), ...(opts.shuffle !== undefined ? { shuffle: opts.shuffle } : {}) },
    })
  },
  advance: (reports: Report[]) => api<Queue>(`${base}/advance`, { method: 'POST', body: { reports } }),
  position: (itemId: string, ms: number) => api<void>(`${base}/position`, { method: 'PUT', body: { item_id: itemId, position_ms: Math.max(0, Math.round(ms)) } }),
  /** The place, as the page goes away (a reload, a closed tab): sent even as the page closes, so the queue resumes there (lot 5). */
  positionOnLeave: (itemId: string, ms: number) =>
    void fetch(`${base}/position`, {
      method: 'PUT',
      keepalive: true,
      credentials: 'include',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken() }, // i18n-ignore: header names
      body: JSON.stringify({ item_id: itemId, position_ms: Math.max(0, Math.round(ms)) }),
    }).catch(() => {}),
  /** The account's queues, the latest first: « Reprendre la musique » and « Écouter sur… » (lot 5). */
  queues: () => api<{ items: DeviceQueue[] }>('/api/v1/music/queues').then((r) => r.items), // i18n-ignore: API path
  /** `from`: that device's queue, copied here at its song and place; `to`: this queue sent there, which stops here. */
  transfer: (dir: 'from' | 'to', deviceId: string) => api<Queue>(`${base}/transfer`, { method: 'POST', body: { [dir]: deviceId } }),
  set: (s: { autoplay?: boolean; shuffle?: boolean; repeat?: Repeat }) => api<Queue>(base, { method: 'PATCH', body: s }),
  /** « Lire ensuite » (`next`) or « Ajouter à la file » (`last`): songs of the library, or YouTube songs with what they show. */
  add: (version: number, mode: 'next' | 'last', songs: ({ track_id: string } | Song)[]) =>
    edit(version, `${base}/items`, 'POST', { mode, tracks: songs.slice(0, 50).map((x) => ('track_id' in x ? { track_id: x.track_id } : song(x))) }),
  remove: (version: number, itemId: string) => edit(version, `${base}/items/${encodeURIComponent(itemId)}`, 'DELETE'),
  /** These coming songs first, in this order; the others follow in theirs. */
  order: (version: number, itemIds: string[]) => edit(version, `${base}/order`, 'PUT', { item_ids: itemIds }),
  /** Empties what comes, or one part of it. */
  clear: (version: number, part?: 'next_up' | 'context' | 'auto') => edit(version, `${base}/upcoming${part ? `?part=${part}` : ''}`, 'DELETE'),
  feedback: (action: 'like' | 'unlike' | 'not_this' | 'undo_not_this', it: QueueItem) =>
    api<void>('/api/v1/music/feedback', {
      method: 'POST',
      body: { action, item_id: it.id, ...(it.track_id ? { track_id: it.track_id } : it.video_id ? { video_id: it.video_id } : {}) },
    }),
}

/* ---------- Pure steps, shared by the player and its tests ---------- */

/**
 * The song after `cur`, taken at once from what the queue holds: the queue as
 * it stands after the step, the song to play (none: the music waits at the
 * end, the server may still bring the radio).
 */
export function stepFrom(q: Queue, cur: QueueItem | null | undefined): { queue: Queue; next: QueueItem | null } {
  const at = cur ? q.upcoming.findIndex((x) => x.id === cur.id) : -1
  const upcoming = q.upcoming.slice(at + 1)
  const i = upcoming.findIndex((x) => !x.unavailable)
  if (i < 0) return { queue: { ...q, previous: cur ?? q.previous, current: cur ?? q.current, upcoming }, next: null }
  return { queue: { ...q, previous: cur ?? q.previous, current: upcoming[i], upcoming: upcoming.slice(i + 1) }, next: upcoming[i] }
}

/** « Précédent » in the first 3 s: the song before, when the queue has one. */
export function previousOf(q: Queue): { queue: Queue; prev: QueueItem } | null {
  if (!q.previous) return null
  return { queue: { ...q, previous: null, current: q.previous, upcoming: q.current ? [q.current, ...q.upcoming] : q.upcoming }, prev: q.previous }
}

/** The first song a fresh queue plays: the current one, else the first available. */
export function firstOf(q: Queue): QueueItem | null {
  if (q.current && !q.current.unavailable) return q.current
  return q.upcoming.find((x) => !x.unavailable) ?? null
}

/**
 * A song of a queue, told apart from others: item ids are stable within one
 * queue only, and a new queue (started elsewhere, transferred here) numbers
 * its songs from 1 again.
 */
export const itemKey = (it: QueueItem) => `${it.id}|${it.track_id ?? it.video_id ?? ''}`

/**
 * The ids of the coming songs with `itemId` moved by `by` places (-1 up, 1
 * down), for PUT /order; null when it cannot move that way.
 */
export function movedOrder(upcoming: QueueItem[], itemId: string, by: -1 | 1): string[] | null {
  const ids = upcoming.map((x) => x.id)
  const i = ids.indexOf(itemId)
  const j = i + by
  if (i < 0 || j < 0 || j >= ids.length) return null
  ;[ids[i], ids[j]] = [ids[j], ids[i]]
  return ids.slice(0, Math.max(i, j) + 1)
}

/** Within the first 3 s of a song, « Précédent » goes back; after, it restarts the song. */
export const PREVIOUS_WINDOW_S = 3

export const passingAudio = (videoId: string) => `/api/v1/music/youtube/passing/${encodeURIComponent(videoId)}/audio` // i18n-ignore: API path

/**
 * The song as the player shows it: inside `ctx` (the album or playlist page it
 * was started from) when it is one of its tracks, so the page marks it;
 * otherwise an album of one.
 */
export function asAlbum(it: QueueItem, ctx: Album | null): { album: Album; index: number } {
  if (ctx && it.track_id && it.part === 'context') {
    const i = ctx.tracks.findIndex((x) => x.id === it.track_id)
    if (i >= 0) return { album: ctx, index: i }
  }
  const passing = it.source === 'youtube'
  const album: Album = {
    id: it.album_id && !passing ? it.album_id : `queue:${it.id}`,
    title: it.album || it.title,
    artist: it.artist,
    artistId: undefined,
    year: 0,
    genre: '',
    format: it.format ? it.format.codec.toUpperCase() : '',
    hiRes: !!it.format?.hi_res,
    palette: ['#141416', '#f5f5f6', '#c4472f'],
    motif: 'orb',
    tracks: [
      {
        n: 1,
        title: it.title,
        duration: (it.duration_ms ?? 0) / 1000,
        ...(passing ? { url: it.audio_url ?? (it.video_id ? passingAudio(it.video_id) : undefined), videoId: it.video_id } : { id: it.track_id }),
        artist: it.artist,
        album: it.album,
        albumId: passing ? undefined : it.album_id,
        cover: it.cover_url,
        reason: it.reason?.text,
        // Out of its album the song plays at its own loudness.
        gain: gainOf(it)?.track_db ?? gainOf(it)?.album_db,
      },
    ],
    addedDaysAgo: 0,
    cover: it.cover_url,
    server: { trackCount: 1, durationMs: it.duration_ms ?? 0 },
    ...(passing || !it.album_id ? { href: '/musique' } : {}), // i18n-ignore: route
  }
  return { album, index: 0 }
}

type Passing = { state: 'coming' | 'ready' | 'failed'; progress: number; error?: string }
const sleep = (ms: number) => new Promise((r) => window.setTimeout(r, ms))

/**
 * A passing song not ready yet: waited for (the server brings the next one
 * itself, never two at once). Resolves true once it can play, false if
 * YouTube refuses it or `alive` turns false.
 */
export async function waitPassing(videoId: string, alive: () => boolean): Promise<boolean> {
  const deadline = Date.now() + 5 * 60_000
  while (alive() && Date.now() < deadline) {
    try {
      const st = await api<Passing>(`/api/v1/music/youtube/passing/${encodeURIComponent(videoId)}`, { method: 'POST' }) // i18n-ignore: API path
      if (st.state === 'ready') return true
      if (st.state === 'failed') return false
    } catch {
      return false
    }
    await sleep(1000)
  }
  return false
}
