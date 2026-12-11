/*
 * Recognise what a download is before it arrives, from its real file name
 * (read from the link, the magnet "dn=", the .torrent, or asked to Mega-Debrid
 * or the host when the link doesn't carry it). Two steps, as the server does:
 * 1. parse the name: kind (film, series, music), title, year, season/episode,
 *    artist and album, quality, codecs, group;
 * 2. look it up, library first, then the metadata providers (TMDB for films and
 *    series, MusicBrainz for music), and keep the best match plus alternatives
 *    the viewer can pick from. Once downloaded, the file is imported as that.
 * Demo: a small local index stands in for the library and the providers.
 */
import { browseItems, featured } from '../../data/mock'
import { albums } from '../../data/music'
import { allSeries } from '../../data/titles'
import { t } from '../../i18n'
import type { ApiDownloadGuess } from '../../lib/downloads'

export type MediaKind = 'movie' | 'series' | 'music' | 'other'

export type Parsed = {
  raw: string
  kind: MediaKind
  title: string
  year?: number
  season?: number
  episode?: number
  artist?: string
  resolution?: string
  tags: string[]
  group?: string
}

type Art = { name: string; kind: 'backdrop' | 'still' | 'poster' } | { album: string }

export type Match = {
  key: string
  id?: string
  title: string
  /** Music: the artist. */
  by?: string
  year: number
  kind: Exclude<MediaKind, 'other'>
  art?: Art
  /** Already in the library: the download adds a version, an episode or tracks. */
  inLibrary: boolean
  /** Where the identification comes from. */
  source: 'library' | 'TMDB' | 'MusicBrainz'
  score: number
}

/** Where a match comes from, as shown: the library's name in the language shown, the providers' own. */
export const sourceName = (s: Match['source']) => (s === 'library' ? t.downloads.library : s)

export type Identified = {
  parsed: Parsed
  /** Recognised content, or none (proposed for identification after import). */
  match?: Match
  /** Other plausible matches, best first, for the viewer to correct. */
  alternatives: Match[]
  confidence: number
  /** The server recognised it (no score to show). */
  server?: boolean
}

const videoTags: [RegExp, string][] = [
  [/\b(2160p|4k|uhd)\b/i, '4K'],
  [/\b1080p\b/i, '1080p'],
  [/\b720p\b/i, '720p'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  [/\b(dv|dovi|dolby\.?vision)\b/i, 'Dolby Vision'],
  [/\bhdr10\+|hdr10plus\b/i, 'HDR10+'],
  [/\bhdr(10)?\b/i, 'HDR'],
  [/\bremux\b/i, 'Remux'],
  [/\bblu-?ray\b/i, 'Blu-ray'],
  [/\bweb-?dl\b/i, 'WEB-DL'],
  [/\b(x265|h\.?265|hevc)\b/i, 'HEVC'],
  [/\b(x264|h\.?264|avc)\b/i, 'H.264'],
  [/\bav1\b/i, 'AV1'],
  [/\batmos\b/i, 'Atmos'],
  [/\b(truehd)\b/i, 'TrueHD'],
  [/\b(multi|vff|vfq|truefrench|french)\b/i, 'VF'],
  [/\bvostfr\b/i, 'VOSTFR'],
]

const audioTags: [RegExp, string][] = [
  [/\bflac\b/i, 'FLAC'],
  [/\b(24\s?bit|24-(44|48|88|96|192))\b/i, 'Hi-Res'],
  [/\bmp3\b/i, 'MP3'],
  [/\b(320|v0)\b/i, '320 kb/s'],
  [/\balac\b/i, 'ALAC'],
  [/\b(web)\b/i, 'WEB'],
  [/\b(cd|cdda)\b/i, 'CD'],
  // Said in the language shown, by parseRelease.
  [/\bvinyl\b/i, 'vinyl'],
]

const musicSignal = /\b(flac|mp3|alac|aac|320|v0|24\s?bit|lossless|discography|album|ep|single|ost)\b|\.(flac|mp3|m4a|ogg|opus)$/i

/** Parse a name like "Dune.Part.Two.2024.2160p…mkv" or "Daft Punk - Random Access Memories (2013) [FLAC]". */
export function parseRelease(raw: string): Parsed {
  const base = raw.replace(/\.(mkv|mp4|avi|mov|m4v|ts|webm|zip|rar|7z|iso|torrent|flac|mp3|m4a)$/i, '')
  const groupMatch = base.match(/-([A-Za-z0-9]+)$/)
  const clean = base.replace(/-[A-Za-z0-9]+$/, '').replace(/[._]+/g, ' ').replace(/[[\]()]/g, ' ').replace(/\s+/g, ' ').trim()
  const yearMatch = clean.match(/\b(19[2-9]\d|20[0-4]\d)\b/)
  const se = clean.match(/\bS(\d{1,2})\s?E(\d{1,3})\b/i)
  const isMusic = !se && musicSignal.test(raw) && !/\b(2160p|1080p|720p|x26[45]|hevc|bluray|web-?dl)\b/i.test(raw)

  if (isMusic) {
    // "Artist - Album (Year) [tags]" or scene style "Artist-Album-WEB-2013-GROUP".
    const dashed = base.replace(/[._]+/g, ' ')
    const parts = dashed.split(/\s+-\s+|-(?=[A-Z])/).map((p) => p.trim()).filter(Boolean)
    const artist = parts[0] ?? ''
    const albumRaw = parts[1] ?? clean
    const album = albumRaw.replace(/[[(].*$/, '').replace(/\b(19|20)\d\d\b.*$/, '').replace(/\b(flac|mp3|web|cd|24bit|16bit|320)\b.*$/i, '').trim()
    return {
      raw,
      kind: 'music',
      title: album || albumRaw,
      artist,
      year: yearMatch ? Number(yearMatch[1]) : undefined,
      tags: audioTags.filter(([r]) => r.test(raw)).map(([, tag]) => (tag === 'vinyl' ? t.downloads.recognition.vinyl : tag)),
      group: groupMatch?.[1],
    }
  }

  const tags = videoTags.filter(([r]) => r.test(clean)).map(([, t]) => t)
  const cut = [yearMatch?.index, se?.index, ...videoTags.map(([r]) => clean.search(r)).filter((i) => i > 0)].filter((i): i is number => i !== undefined && i > 0)
  const title = (cut.length ? clean.slice(0, Math.min(...cut)) : clean).replace(/[\s([-]+$/, '').trim()
  const looksVideo = /\.(mkv|mp4|avi|mov|m4v|ts|webm)$/i.test(raw) || tags.length > 0 || !!se
  return {
    raw,
    kind: se ? 'series' : looksVideo ? 'movie' : 'other',
    title,
    year: yearMatch ? Number(yearMatch[1]) : undefined,
    season: se ? Number(se[1]) : undefined,
    episode: se ? Number(se[2]) : undefined,
    resolution: tags.find((t) => t === '4K' || t === '1080p' || t === '720p'),
    tags: tags.filter((t) => t !== '4K' && t !== '1080p' && t !== '720p'),
    group: groupMatch?.[1],
  }
}

const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()
    .replace(/&/g, 'and')
    .replace(/[^a-z0-9]+/g, ' ')
    .trim()

type Entry = Omit<Match, 'score' | 'key'> & { aliases: string[] }

/** Original titles of the library's content (the providers know them all). */
const originals: Record<string, string[]> = !(import.meta.env.VITE_DEMO === 'true') || import.meta.env.VITE_DEMO_OPEN === 'true' ? {} : {
  // i18n-ignore: release tag or title known to the demo providers (data)
  'Dune : Deuxième partie': ['Dune Part Two', 'Dune 2'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  Matrix: ['The Matrix'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  'Mad Max : Fury Road': ['Mad Max Fury Road'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  'Avengers : Endgame': ['Avengers Endgame'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  'Les Gardiens de la Galaxie': ['Guardians of the Galaxy'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  'Hunger Games': ['The Hunger Games'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  'Spider-Man : No Way Home': ['Spider-Man No Way Home', 'Spider Man No Way Home'],
  // i18n-ignore: release tag or title known to the demo providers (data)
  'Avengers : Infinity War': ['Avengers Infinity War'],
  Fondation: ['Foundation'],
}

/* The demo's TMDB: a few films not in the library, including near-homonyms to show alternatives. */
const tmdb: Entry[] = !(import.meta.env.VITE_DEMO === 'true') ? [] : [
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Big Buck Bunny', aliases: [], year: 2008, kind: 'movie', inLibrary: false, source: 'TMDB' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Sintel', aliases: [], year: 2010, kind: 'movie', inLibrary: false, source: 'TMDB' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Tears of Steel', aliases: [], year: 2012, kind: 'movie', inLibrary: false, source: 'TMDB' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Elephants Dream', aliases: [], year: 2006, kind: 'movie', inLibrary: false, source: 'TMDB' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Cosmos Laundromat', aliases: [], year: 2015, kind: 'movie', inLibrary: false, source: 'TMDB' },
  // Not in the public demo: works nobody may show there.
  ...(import.meta.env.VITE_DEMO_OPEN === 'true' ? [] : [
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Dune', aliases: [], year: 2021, kind: 'movie', inLibrary: false, source: 'TMDB' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Dune', aliases: [], year: 1984, kind: 'movie', inLibrary: false, source: 'TMDB' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Interstellar : Behind the Scenes', aliases: [], year: 2015, kind: 'movie', inLibrary: false, source: 'TMDB' },
  ] satisfies Entry[]),
]

/* The demo's MusicBrainz: well-known albums not in the library. */
const musicbrainz: Entry[] = !(import.meta.env.VITE_DEMO === 'true') || import.meta.env.VITE_DEMO_OPEN === 'true' ? [] : [
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Random Access Memories', by: 'Daft Punk', aliases: [], year: 2013, kind: 'music', inLibrary: false, source: 'MusicBrainz' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'OK Computer', by: 'Radiohead', aliases: [], year: 1997, kind: 'music', inLibrary: false, source: 'MusicBrainz' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Racine carrée', by: 'Stromae', aliases: ['Racine carree'], year: 2013, kind: 'music', inLibrary: false, source: 'MusicBrainz' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Moon Safari', by: 'Air', aliases: [], year: 1998, kind: 'music', inLibrary: false, source: 'MusicBrainz' },
  // i18n-ignore: release tag or title known to the demo providers (data)
  { title: 'Chaleur humaine', by: 'Christine and the Queens', aliases: [], year: 2014, kind: 'music', inLibrary: false, source: 'MusicBrainz' },
]

const index: Entry[] = [
  ...featured.map((f) => ({
    title: f.title,
    aliases: originals[f.title] ?? [],
    year: f.year,
    kind: f.kind === 'series' ? ('series' as const) : ('movie' as const),
    id: f.id,
    art: f.backdrop ? { name: f.backdrop, kind: 'backdrop' as const } : undefined,
    inLibrary: true,
    source: 'library' as const,
  })),
  ...allSeries()
    .filter((s) => !featured.some((f) => f.id === s.id))
    .map((s) => ({
      title: s.title,
      aliases: originals[s.title] ?? [],
      year: s.year,
      kind: 'series' as const,
      id: s.id,
      art: s.backdrop ? { name: s.backdrop, kind: s.backdropKind ?? ('backdrop' as const) } : undefined,
      inLibrary: true,
      source: 'library' as const,
    })),
  ...browseItems
    .filter((b) => !featured.some((f) => f.title === b.title))
    .map((b) => ({ title: b.title, aliases: originals[b.title] ?? [], year: b.year, kind: 'movie' as const, id: b.id, art: { name: b.poster, kind: 'poster' as const }, inLibrary: true, source: 'library' as const })),
  ...albums.map((a) => ({ title: a.title, by: a.artist, aliases: [], year: a.year, kind: 'music' as const, id: a.id, art: { album: a.id }, inLibrary: true, source: 'library' as const })),
  ...tmdb,
  ...musicbrainz,
]

function titleScore(q: string, name: string) {
  const n = fold(name)
  if (!n || !q) return 0
  if (n === q) return 0.9
  if (n.startsWith(q) || q.startsWith(n)) return 0.72
  const a = new Set(q.split(' '))
  const b = n.split(' ')
  const common = b.filter((w) => a.has(w)).length
  return common / Math.max(a.size, b.length) > 0.6 ? 0.6 : 0
}

/**
 * Recognise a name. `pick` forces one of the alternatives (the viewer's correction).
 */
export function identify(raw: string, pick?: string): Identified {
  const parsed = parseRelease(raw)
  const q = fold(parsed.title)
  const scored: Match[] = []
  for (const e of index) {
    // Music only matches music, video only video.
    if ((parsed.kind === 'music') !== (e.kind === 'music')) continue
    let score = Math.max(...[e.title, ...e.aliases].map((n) => titleScore(q, n)))
    if (!score) continue
    if (e.kind === 'music' && parsed.artist && e.by) score += fold(parsed.artist) === fold(e.by) ? 0.08 : -0.2
    if (parsed.year) score += parsed.year === e.year ? 0.08 : -0.18
    if (e.kind !== 'music' && (parsed.season !== undefined) === (e.kind === 'series')) score += 0.02
    const { aliases: _aliases, ...rest } = e
    scored.push({ ...rest, key: `${e.source}:${e.title}:${e.year}`, score: Math.min(0.99, score) })
  }
  scored.sort((a, b) => b.score - a.score)
  const plausible = scored.filter((m) => m.score >= 0.4).slice(0, 4)
  const picked = pick ? plausible.find((m) => m.key === pick) : undefined
  const best = picked ?? (plausible[0] && plausible[0].score >= 0.55 ? plausible[0] : undefined)
  return {
    parsed,
    match: best,
    alternatives: plausible.filter((m) => m !== best),
    confidence: picked ? 1 : (best?.score ?? 0),
  }
}

const guessSource: Record<ApiDownloadGuess['source'], Match['source']> = { tmdb: 'TMDB', musicbrainz: 'MusicBrainz', library: 'library' }

/**
 * What the server found from a download's name when it was added (V2), in place
 * of the local reading's match (the demo's index); the name's own reading (tags,
 * episode) stays.
 */
export function withGuess(media: Identified, g: ApiDownloadGuess | undefined): Identified {
  if (!g) return media
  const kind = g.kind === 'album' ? 'music' : g.kind
  const match: Match = {
    key: `server:${g.source}:${g.title}`,
    title: g.title,
    by: g.artist,
    year: g.year ?? 0,
    kind,
    inLibrary: g.source === 'library',
    source: guessSource[g.source],
    score: 1,
  }
  return { ...media, parsed: { ...media.parsed, kind, artist: g.artist ?? media.parsed.artist }, match, alternatives: [], confidence: 1, server: true }
}

/** The display name hidden in a magnet link ("dn="). */
export const magnetName = (magnet: string) => {
  const m = magnet.match(/[?&]dn=([^&]+)/i)
  return m ? decodeURIComponent(m[1].replace(/\+/g, ' ')) : ''
}
