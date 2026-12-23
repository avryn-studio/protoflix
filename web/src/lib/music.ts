import { resource } from '../api/store'
import type { components } from '../api/schema'
import type { Album } from '../data/music'
import { api } from './api'
import { formatNumber, t } from '../i18n'
import { gainOf } from './musicQueue'

/*
 * The server's music (ADR 0025): albums, artists and tracks as the library
 * analysed them, turned into the shape the music pages already draw. There
 * is no palette or motif on the server: an album's accent is derived from
 * its id, and an album without a cover shows a plain ground, never a drawn
 * sleeve that would pass for its own.
 */

type S = components['schemas']
export type ApiAlbum = S['AlbumSummary']
export type ApiAlbumDetail = S['AlbumDetail']
export type ApiArtist = S['MusicArtist']

/** Accents that sit well on the dark ground; one per album, always the same. */
const accents = ['#d66bc4', '#6f8fd8', '#3fb6b0', '#d9a441', '#c4472f', '#8a7bd8', '#5fae6e', '#e07b54']
export const accentOf = (id: string) => {
  let h = 0
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) | 0
  return accents[Math.abs(h) % accents.length]
}

/** « FLAC 24 bits · 96 kHz », « MP3 · 320 kb/s »: only what the analysis found. */
export function formatText(f?: ApiAlbum['format']) {
  if (!f) return ''
  const tm = t.catalog.music
  const parts = [f.codec.toUpperCase()]
  if (f.lossless && f.bit_depth) parts.push(tm.bits(f.bit_depth))
  if (f.sample_rate) parts.push(tm.khz(formatNumber(f.sample_rate / 1000, f.sample_rate % 1000 ? 1 : 0)))
  if (!f.lossless && f.bit_rate) parts.push(tm.kbps(Math.round(f.bit_rate / 1000)))
  return parts.join(' · ')
}

/** An artist's name; the artist of compilations in the reader's language. */
export const artistName = (a: { name: string; various?: boolean }) => (a.various ? t.catalog.music.variousArtists : a.name)

export function toAlbum(a: ApiAlbum | ApiAlbumDetail): Album {
  const accent = accentOf(a.id)
  const tracks = 'tracks' in a ? a.tracks : []
  return {
    id: a.id,
    title: a.title,
    artist: artistName(a.artist),
    artistId: a.artist.id,
    year: a.year ?? 0,
    genre: a.genres[0] ?? '',
    format: formatText(a.format),
    hiRes: !!a.format?.hi_res,
    palette: ['#141416', '#f5f5f6', accent],
    motif: 'orb',
    // Within its album a song keeps the album's loudness: a quiet intro stays quiet (ReplayGain, lot 4).
    tracks: tracks.map((x) => ({ n: x.number, disc: x.disc, title: x.title, duration: x.duration_ms / 1000, id: x.id, artist: x.artist, available: x.available, gain: gainOf(x)?.album_db ?? gainOf(x)?.track_db })),
    addedDaysAgo: Math.max(0, Math.floor((Date.now() - Date.parse(a.added_at)) / 86_400_000)),
    cover: a.cover_url,
    server: { trackCount: a.track_count, durationMs: a.duration_ms },
  }
}

type Page<T> = { items: T[]; next_cursor?: string; total?: number }

/** Every page of a list, up to a bound (a personal library: thousands at most). */
async function all<T>(path: string, signal: AbortSignal, max = 2000) {
  const out: T[] = []
  let cursor: string | undefined
  let total = 0
  do {
    const sep = path.includes('?') ? '&' : '?'
    const page = await api<Page<T>>(`${path}${sep}limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`, { signal })
    out.push(...page.items)
    total = page.total ?? out.length
    cursor = page.next_cursor
  } while (cursor && out.length < max)
  return { items: out, total }
}

/** All albums, newest first. */
export const musicAlbumsResource = resource<[], { items: ApiAlbum[]; total: number }>({
  name: 'music.albums',
  fetch: (_, signal) => all<ApiAlbum>('/api/v1/music/albums?sort=recent', signal), // i18n-ignore: API path
  fresh: 60_000,
})

export const musicArtistsResource = resource<[], { items: ApiArtist[]; total: number }>({
  name: 'music.artists',
  fetch: (_, signal) => all<ApiArtist>('/api/v1/music/artists', signal), // i18n-ignore: API path
  fresh: 60_000,
})

/** The albums this account listened to last. */
export const musicRecentResource = resource<[], ApiAlbum[]>({
  name: 'music.recent',
  fetch: (_, signal) => api<{ items: ApiAlbum[] }>('/api/v1/music/recent?limit=12', { signal }).then((r) => r.items), // i18n-ignore: API path
  fresh: 30_000,
})

export const musicAlbumResource = resource<[string], ApiAlbumDetail>({
  name: 'music.album',
  fetch: ([id], signal) => api(`/api/v1/music/albums/${encodeURIComponent(id)}`, { signal }),
  fresh: 300_000,
})

export type MusicSearch = {
  artists: ApiArtist[]
  albums: ApiAlbum[]
  tracks: (S['MusicTrack'] & { album_title: string; cover_url: string })[]
}

/** Artists, albums and songs of the library whose name holds q. */
export const musicSearchResource = resource<[string], MusicSearch>({
  name: 'music.search',
  fetch: ([q], signal) => api<MusicSearch>(`/api/v1/music/search?q=${encodeURIComponent(q)}&limit=12`, { signal }), // i18n-ignore: API path
  fresh: 60_000,
})

/** What the home's tile shows: how many albums, and the newest three. */
export const musicTileResource = resource<[], { total: number; items: ApiAlbum[] }>({
  name: 'music.tile',
  fetch: (_, signal) => api<Page<ApiAlbum>>('/api/v1/music/albums?limit=3', { signal }).then((r) => ({ total: r.total ?? r.items.length, items: r.items })), // i18n-ignore: API path
  fresh: 60_000,
  events: { 'catalog.changed': 'signal' },
})

/** Whether this server has any music for this account: the music entry shows only then. */
export const musicCountResource = resource<[], number>({
  name: 'music.count',
  fetch: (_, signal) => api<Page<ApiAlbum>>('/api/v1/music/albums?limit=1', { signal }).then((r) => r.total ?? r.items.length), // i18n-ignore: API path
  fresh: 300_000,
  persist: true,
})
