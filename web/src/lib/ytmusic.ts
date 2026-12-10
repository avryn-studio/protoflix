import { useSyncExternalStore } from 'react'
import { invalidate, peek, prefetch, resource } from '../api/store'
import { downloadsResource } from '../api/resources/downloads'
import { librariesResource } from '../api/resources/admin'
import { onAccountLeft } from './accountTraces'
import { api, ApiError } from './api'
import { downloadsApi } from './downloads'
import type { ApiDownload } from './downloads'
import { musicAlbumResource, toAlbum } from './music'
import type { Album } from '../data/music'
import { setAfterTrack } from './player'

/*
 * YouTube Music in the music page (ADR 0051): suggestions drawn from what the
 * module's account listens to, a search, and the pages of albums, artists and
 * playlists. Showing them downloads nothing; a song is downloaded when it is
 * played or added, then plays from the library as soon as it is there.
 */

export type YtKind = 'track' | 'album' | 'artist' | 'playlist'

export type YtItem = {
  kind: YtKind
  id: string
  title: string
  subtitle?: string
  artist?: string
  album?: string
  year?: string
  seconds?: number
  image?: string
  link?: string
}

export type YtShelf = {
  id: string
  title: string
  why?: string
  items: YtItem[]
}
export type YtHome = { account: boolean; shelves: YtShelf[] }
export type YtPage = YtItem & { tracks?: YtItem[]; shelves?: YtShelf[] }

const base = '/api/v1/music/youtube' // i18n-ignore: API path

export const ytHomeResource = resource<[], YtHome>({
  name: 'ytmusic.home',
  fetch: (_, signal) => api<YtHome>(base, { signal }),
  fresh: 15 * 60_000,
})

/** Draws the suggestions again, past the module's cache. */
export async function refreshHome() {
  await api<YtHome>(`${base}?fresh=1`)
  invalidate(ytHomeResource)
}

export const ytSearchResource = resource<[string], YtShelf[]>({
  name: 'ytmusic.search',
  // i18n-ignore: API path
  fetch: ([q], signal) => api<{ shelves: YtShelf[] }>(`${base}/search?q=${encodeURIComponent(q)}`, { signal }).then((r) => r.shelves),
  fresh: 10 * 60_000,
})

export const ytPageResource = resource<[string], YtPage>({
  name: 'ytmusic.page',
  fetch: ([id], signal) => api<YtPage>(`${base}/pages/${encodeURIComponent(id)}`, { signal }),
  fresh: 10 * 60_000,
})

export const ytPath = (id: string) => `/musique/youtube/${encodeURIComponent(id)}`

/* ---------- Followed playlists: kept in the library ---------- */

export type YtFollow = { page_id: string; title: string; image?: string; since: string; synced_at?: string; added: number; waiting: number; error?: string }

/** A Mix is endless and drawn for the listener: it is played, not followed. The editorial RDCLAK lists are playlists. */
export const isMix = (page: string) => {
  const id = page.startsWith('VL') ? page.slice(2) : page
  return id.startsWith('RD') && !id.startsWith('RDCLAK')
}

/** The playlists this account follows; null when this server cannot follow any. */
export const ytFollowsResource = resource<[], YtFollow[] | null>({
  name: 'ytmusic.follows',
  fetch: (_, signal) =>
    api<{ follows: YtFollow[] }>(`${base}/follows`, { signal }).then(
      (r) => r.follows,
      (e: unknown) => {
        if (e instanceof ApiError && (e.status === 503 || e.status === 501)) return null
        throw e
      },
    ),
  fresh: 30_000,
})

/** Follows a playlist: its songs come into the library, then its new ones. */
export async function followPlaylist(page: string) {
  const f = await api<YtFollow>(`${base}/follows/${encodeURIComponent(page)}`, { method: 'PUT' })
  invalidate(ytFollowsResource)
  return f
}

/** Stops following; what came stays. */
export async function unfollowPlaylist(page: string) {
  await api<void>(`${base}/follows/${encodeURIComponent(page)}`, { method: 'DELETE' })
  invalidate(ytFollowsResource)
}

/* ---------- The listener's own YouTube account (ADR 0059) ---------- */

/** Linked or not, and the code to type while a link is under way. */
export type YtLink = { linked: boolean; asking?: boolean; code?: string; url?: string; until?: string; error?: string }

/** null: the module does not know it yet (before 1.0.9). */
export const ytLinkResource = resource<[], YtLink | null>({
  name: 'ytmusic.link',
  fetch: (_, signal) =>
    api<YtLink>(`${base}/link`, { signal }).catch((e: unknown) => {
      if (e instanceof ApiError && e.status === 501) return null
      throw e
    }),
  fresh: 0,
})

async function linkCall(method: 'POST' | 'DELETE') {
  const st = await api<YtLink>(`${base}/link`, { method })
  invalidate(ytLinkResource)
  return st
}

/** Asks Google for a code: it comes in a few seconds (asking, then code). */
export const startLink = () => linkCall('POST')
/** Unlinks the account, or drops the link under way. */
export const dropLink = () => linkCall('DELETE')

/** Linked or unlinked: the suggestions and the account's pages are drawn again. */
export async function linkChanged() {
  invalidate(ytPageResource)
  await refreshHome()
}

/* ---------- Getting a song: download, then play ---------- */

export type GetState = {
  state: 'asking' | 'coming' | 'ready' | 'failed'
  progress: number
  albumId?: string
  /** Played in passing by the chaining, not kept in the library (ADR 0051). */
  passing?: boolean
}

const KEPT = 'protoflix.ytmusic.got' // i18n-ignore: storage key
const states = new Map<string, GetState>()
const listeners = new Set<() => void>()
let version = 0

/** Links already in the library, kept across visits: getting one again plays it. */
function kept(): Record<string, string> {
  try {
    return JSON.parse(localStorage.getItem(KEPT) ?? '{}') as Record<string, string>
  } catch {
    return {}
  }
}
function keep(link: string, albumId: string) {
  const k = kept()
  k[link] = albumId
  try {
    localStorage.setItem(KEPT, JSON.stringify(k))
  } catch {
    /* full or closed: the next get downloads it again */
  }
}

function set(link: string, s: GetState) {
  states.set(link, s)
  version++
  listeners.forEach((l) => l())
}

// Another account, or none: the links this one got are not shown to the next (audit V1, zone 7).
onAccountLeft(() => {
  states.clear()
  version++
  listeners.forEach((l) => l())
})

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => listeners.delete(l)
}

/** Where a link stands: being downloaded, in the library, or nothing yet. */
export function useGetState(link?: string): GetState | undefined {
  useSyncExternalStore(subscribe, () => version)
  if (!link) return undefined
  const s = states.get(link)
  if (s) return s
  const album = kept()[link]
  return album ? { state: 'ready', progress: 1, albumId: album } : undefined
}

function musicLibrary(): string | undefined {
  const libs = peek(librariesResource) ?? []
  return (libs.find((l) => l.kind === 'music' && l.accepts_downloads) ?? libs.find((l) => l.kind === 'music'))?.id
}

const sleep = (ms: number) => new Promise((r) => window.setTimeout(r, ms))

/** The download until it is in the library, its progress told on the way. */
async function follow(link: string, id: string): Promise<ApiDownload> {
  const deadline = Date.now() + 15 * 60_000
  for (;;) {
    const list = await api<ApiDownload[]>('/api/v1/downloads') // i18n-ignore: API path
    const d = list.find((x) => x.id === id)
    if (!d) throw new Error('gone') // i18n-ignore: internal
    if (d.state === 'failed') throw new Error(d.error?.message ?? 'failed') // i18n-ignore: internal
    if (d.state === 'completed' && d.work?.item_id) return d
    set(link, { state: 'coming', progress: d.progress })
    if (Date.now() > deadline) throw new Error('too long') // i18n-ignore: internal
    await sleep(d.state === 'completed' ? 800 : 1200)
  }
}

/**
 * Brings a link into the music library, or finds it there: the album it
 * became. A song already got this session or before is not downloaded again.
 */
export async function getLink(link: string): Promise<Album> {
  const now = states.get(link)
  const known = (now?.passing ? undefined : now?.albumId) ?? kept()[link]
  if (known) {
    try {
      await prefetch(musicAlbumResource, known)
      const a = peek(musicAlbumResource, known)
      if (a) return toAlbum(a)
    } catch {
      /* gone from the library: download it again */
    }
  }
  await prefetch(librariesResource)
  const lib = musicLibrary()
  if (!lib) throw new Error('no-library') // i18n-ignore: internal
  set(link, { state: 'asking', progress: 0 })
  try {
    const d = await downloadsApi.add({
      source: { kind: 'url', url: link },
      destination_library_id: lib,
    })
    const done = await follow(link, d.id)
    const albumId = done.work!.item_id
    await prefetch(musicAlbumResource, albumId)
    const a = peek(musicAlbumResource, albumId)
    if (!a) throw new Error('no album') // i18n-ignore: internal
    keep(link, albumId)
    set(link, { state: 'ready', progress: 1, albumId })
    invalidate(downloadsResource)
    return toAlbum(a)
  } catch (e) {
    set(link, { state: 'failed', progress: 0 })
    throw e
  }
}

const fold = (s: string) =>
  s
    .toLowerCase()
    .normalize('NFD')
    .replace(/[^\p{L}\p{N}]/gu, '')

/** Which track of the album a song became: by its title, else the first. */
export function trackIndex(album: Album, title: string) {
  const want = fold(title)
  const i = album.tracks.findIndex((t) => fold(t.title) === want)
  if (i >= 0) return i
  const j = album.tracks.findIndex((t) => want.includes(fold(t.title)) || fold(t.title).includes(want))
  return Math.max(0, j)
}

/* ---------- Passing songs: played on, not kept ---------- */

const passingBase = `${base}/passing` // i18n-ignore: API path

/** The song as an album of one, read straight from the server's passing folder. */
function passingAlbum(it: YtItem): Album {
  return {
    id: `yt:${it.id}`,
    title: it.album || it.title,
    artist: it.artist || it.subtitle || '',
    year: 0,
    genre: '',
    format: '',
    hiRes: false,
    palette: ['#141416', '#f5f5f6', '#c4472f'],
    motif: 'orb',
    tracks: [{ n: 1, title: it.title, duration: it.seconds ?? 0, url: `${passingBase}/${encodeURIComponent(it.id)}/audio` }],
    addedDaysAgo: 0,
    cover: it.image,
    server: { trackCount: 1, durationMs: (it.seconds ?? 0) * 1000 },
  }
}

type PassingState = { state: 'coming' | 'ready' | 'failed'; progress: number; error?: string }
const askPassing = (id: string) => api<PassingState>(`${passingBase}/${encodeURIComponent(id)}`, { method: 'POST' })

/** Brings a song the chaining plays, without keeping it in the library. */
export async function getPassing(it: YtItem): Promise<Album> {
  const link = it.link ?? it.id
  const deadline = Date.now() + 10 * 60_000
  for (;;) {
    const st = await askPassing(it.id)
    if (st.state === 'ready') {
      set(link, { state: 'ready', progress: 1, albumId: `yt:${it.id}`, passing: true })
      return passingAlbum(it)
    }
    if (st.state === 'failed' || Date.now() > deadline) {
      set(link, { state: 'failed', progress: 0, passing: true })
      throw new Error(st.error ?? 'failed') // i18n-ignore: internal
    }
    set(link, { state: 'coming', progress: st.progress, passing: true })
    await sleep(1000)
  }
}

/* ---------- The queue: a row or a playlist played on ---------- */

type Play = (album: Album, index: number) => void

/** Songs played one after another, each downloaded just before its turn. */
const queue = { items: [] as YtItem[], pos: -1, album: '', track: -1, play: null as Play | null, run: 0, chained: false }

/** The queue's next songs, for the player's « next up ». */
export const queued = () => (queue.pos >= 0 ? queue.items.slice(queue.pos + 1) : [])

/** The next song, fetched ahead in passing while this one plays (one at a time: the module takes them in turn). */
function ahead() {
  const n = queue.items[queue.pos + 1]
  if (n?.link && !states.get(n.link) && !kept()[n.link]) void askPassing(n.id).catch(() => {})
}

async function playAt(pos: number, run: number) {
  for (let i = pos; i < queue.items.length; i++) {
    const it = queue.items[i]
    if (!it.link) continue
    try {
      // The song chosen comes into the library; the ones after it only pass,
      // unless they are there already.
      const keep = (i === pos && !queue.chained) || !!kept()[it.link]
      const album = keep ? await getLink(it.link) : await getPassing(it)
      if (run !== queue.run) return // something else was started meanwhile
      const track = trackIndex(album, it.title)
      Object.assign(queue, { pos: i, album: album.id, track })
      queue.play?.(album, track)
      ahead()
      return
    } catch {
      if (run !== queue.run) return // a song YouTube refuses: the next one
    }
  }
  queue.pos = -1
}

/**
 * Plays songs from `start` and goes on with the next ones of `items` (a row,
 * a playlist): each is downloaded when its turn comes, the next one ahead.
 */
export function playQueue(play: Play, items: YtItem[], start: number) {
  const songs = items.filter((x) => x.kind === 'track' && x.link)
  const from = Math.max(0, songs.findIndex((x) => x.id === items[start]?.id))
  queue.items = songs
  queue.play = play
  queue.chained = false
  queue.run++
  return playAt(from, queue.run)
}

// At the end of a song of the queue (or on « next »), its next one, not the
// rest of the album it landed in.
setAfterTrack((album, index) => {
  if (queue.pos < 0 || album.id !== queue.album || index !== queue.track) return false
  if (queue.pos + 1 >= queue.items.length) {
    queue.pos = -1
    return false
  }
  queue.chained = true
  void playAt(queue.pos + 1, queue.run)
  return true
})
