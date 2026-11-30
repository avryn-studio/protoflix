import { invalidate, put, resource } from '../api/store'
import type { components } from '../api/schema'
import type { Album } from '../data/music'
import { t } from '../i18n'
import { api, ApiError } from './api'
import { accentOf } from './music'

/*
 * The account's playlists (music): its own, the administrator has no
 * access. A track it may no longer hear drops out of the view and the
 * totals, and comes back with the right. Every change answers with the
 * whole playlist: it is stored as it is, and the list is read again.
 */

type MusicTrack = components['schemas']['MusicTrack']

export type ApiPlaylist = {
  id: string
  name: string
  track_count: number
  duration_ms: number
  /** The first track's album cover. */
  cover_url: string | null
  created_at: string
  updated_at: string
}

export type PlaylistEntry = { entry_id: string; track: MusicTrack; album_title: string }
export type ApiPlaylistDetail = ApiPlaylist & { entries: PlaylistEntry[] }

const base = '/api/v1/music/playlists' // i18n-ignore: API path
const at = (id: string) => `${base}/${encodeURIComponent(id)}`

/** The playlists, the last changed first. */
export const playlistsResource = resource<[], ApiPlaylist[]>({
  name: 'music.playlists',
  fetch: (_, signal) => api<{ items: ApiPlaylist[] }>(base, { signal }).then((r) => r.items),
  fresh: 30_000,
})

export const playlistResource = resource<[string], ApiPlaylistDetail>({
  name: 'music.playlist',
  fetch: ([id], signal) => api(at(id), { signal }),
  fresh: 30_000,
})

function stored(d: ApiPlaylistDetail) {
  put(playlistResource, [d.id], d)
  invalidate(playlistsResource)
  return d
}

export const playlistsApi = {
  create: (name: string) => api<ApiPlaylistDetail>(base, { method: 'POST', body: { name } }).then(stored),
  rename: (id: string, name: string) => api<ApiPlaylistDetail>(at(id), { method: 'PATCH', body: { name } }).then(stored),
  remove: async (id: string) => {
    await api(at(id), { method: 'DELETE' })
    invalidate(playlistsResource)
  },
  add: (id: string, trackIds: string[]) => api<ApiPlaylistDetail>(`${at(id)}/tracks`, { method: 'POST', body: { track_ids: trackIds } }).then(stored),
  order: (id: string, entryIds: string[]) => api<ApiPlaylistDetail>(`${at(id)}/tracks`, { method: 'PUT', body: { entry_ids: entryIds } }).then(stored),
  drop: (id: string, entryId: string) => api<ApiPlaylistDetail>(`${at(id)}/tracks/${encodeURIComponent(entryId)}`, { method: 'DELETE' }).then(stored),
  /** Puts a removed track back where it was: added at the end, then moved to its place. */
  restore: async (id: string, trackId: string, order: string[], oldEntry: string) => {
    const d = await playlistsApi.add(id, [trackId])
    const known = new Set(order)
    const fresh = d.entries.find((e) => !known.has(e.entry_id))
    if (!fresh) return d
    return playlistsApi.order(id, order.map((x) => (x === oldEntry ? fresh.entry_id : x)))
  },
}

/** The order of the entries with one moved from `from` to `to`. */
export function moved<T>(list: T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) return list
  const out = list.slice()
  const [x] = out.splice(from, 1)
  out.splice(to, 0, x)
  return out
}

export const coverOf = (albumId: string) => `/api/v1/music/albums/${encodeURIComponent(albumId)}/cover` // i18n-ignore: API path

/** Up to four covers, one per album, in the order the playlist meets them. */
export function coversOf(entries: PlaylistEntry[]) {
  const seen = new Set<string>()
  const out: string[] = []
  for (const e of entries) {
    if (seen.has(e.track.album_id)) continue
    seen.add(e.track.album_id)
    out.push(coverOf(e.track.album_id))
    if (out.length === 4) break
  }
  return out
}

/** A playlist as the player plays it: an album whose tracks each keep their own album and cover. */
export function toPlaylistAlbum(d: ApiPlaylistDetail): Album {
  return {
    id: d.id,
    title: d.name,
    artist: t.catalog.music.lists.kicker,
    year: 0,
    genre: '',
    format: '',
    hiRes: false,
    palette: ['#141416', '#f5f5f6', accentOf(d.id)],
    motif: 'orb',
    tracks: d.entries.map((e, i) => ({
      n: i + 1,
      title: e.track.title,
      duration: e.track.duration_ms / 1000,
      id: e.track.id,
      artist: e.track.artist,
      available: e.track.available,
      album: e.album_title,
      albumId: e.track.album_id,
      cover: coverOf(e.track.album_id),
    })),
    addedDaysAgo: 0,
    cover: d.cover_url ?? undefined,
    server: { trackCount: d.track_count, durationMs: d.duration_ms },
    href: `/musique/playlist/${d.id}`,
  }
}

/** What to say when the server refuses a change. */
export function refusal(err: unknown, naming = false) {
  const tl = t.catalog.music.lists
  if (err instanceof ApiError && err.code === 'playlist_full') return tl.full
  if (naming && err instanceof ApiError && err.code === 'validation_failed') return tl.nameInvalid
  return tl.failed
}
