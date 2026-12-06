import { codecName } from './codecs'
import { useEffect, useState } from 'react'
import type { Episode, Season, TitleDetail } from '../data/titles'
import type { ArtworkSpec, MediaSummary, ResumeEntry, TechBadge } from '../data/types'
import { api, ApiError } from './api'
import { useServerSession } from './serverSession'
import type { ApiResume } from '../api/resources/me'
import { languageName, normLanguage } from '../i18n/languages'
import { formatBytes, formatRuntime, getLocale, t } from '../i18n'
import { toTrailers } from './trailers'
import type { ApiTrailer } from './trailers'
import { browseQuery, browseResource, catalogResource, sharedOriginsResource } from '../api/resources/catalog'
import type { BrowseFilters, BrowsePage, SharedOrigin } from '../api/resources/catalog'
import { invalidate, resource, useResourceIf } from '../api/store'

/*
 * The server's catalogue (GET /api/v1/items, /items/{id}, /children), turned
 * into the view models the pages already draw (data/types, data/titles), so
 * each page keeps one rendering for the demo and for a real server. Only
 * what the server reports: no invented credits, trailers or similar titles.
 */

/* ---------- Contract shapes (api/openapi.yaml) ---------- */

export type ApiArtwork = { kind: 'poster' | 'backdrop' | 'logo' | 'still' | 'thumb'; url: string; dominant_color?: string; focus_x?: number }

export type ApiItem = {
  id: string
  kind: 'movie' | 'series' | 'season' | 'episode' | 'personal_video' | 'photo'
  title: string
  year?: number
  index_number?: number
  /** A season or an episode nothing named: `title` is the server's stand-in, said here in the reader's language. */
  untitled?: boolean
  genres?: string[]
  duration_ms?: number
  child_count?: number
  badges?: string[]
  artwork?: ApiArtwork[]
  /** Shared by a linked server (ADR 0050); absent for this server's own. */
  origin?: { link_id: string; peer_name: string; server?: string }
  /** arriving: still downloading, playable up to what has arrived (ADR 0048). */
  availability?: 'available' | 'source_offline' | 'missing' | 'arriving'
  progress?: { position_ms: number; completed: boolean } | null
}

export type ApiTrack = {
  id: string
  kind: 'video' | 'audio' | 'subtitle'
  language?: string
  label?: string
  codec?: string
  profile?: string
  width?: number
  height?: number
  bit_depth?: number
  hdr_format?: string
  channels?: number
  channel_layout?: string
  subtitle_format?: 'text' | 'bitmap'
  external?: boolean
  forced?: boolean
  hearing_impaired?: boolean
  default?: boolean
}

export type ApiVersion = {
  id: string
  label: string
  badges?: string[]
  availability?: 'available' | 'source_offline' | 'missing' | 'arriving'
  /** How far a version still downloading is (availability arriving). */
  arrival?: ApiArrival
  technical?: { container?: string; size_bytes?: number; duration_ms?: number; bitrate_bps?: number }
  video?: ApiTrack[]
  audio?: ApiTrack[]
  subtitles?: ApiTrack[]
  /** The main file's chapters, in order (empty when it has none); a title may be empty. */
  chapters?: ApiChapter[]
  /** Seek-bar images; null until the library makes them (see previewFrame). */
  previews?: ApiPreviews | null
  /** What a viewer may want to skip, found by comparing a season's episodes (film time). */
  markers?: ApiMarker[]
}

/** A version still downloading (ADR 0048): watchable_in_s 0 now, -1 unknown. */
export type ApiArrival = { percent: number; rate_bps: number; watchable_in_s: number; paused: boolean }

/** An opening or closing credits span. Starts are reliable; an end may come a little late, and some are missing. */
export type ApiMarker = { kind: 'recap' | 'intro' | 'credits'; start_ms: number; end_ms: number }

/** The marker of this kind the position is inside, if any (its last second excluded: nothing left to skip). */
export const markerAt = (markers: ApiMarker[] | undefined, kind: ApiMarker['kind'], seconds: number) =>
  markers?.find((m) => m.kind === kind && seconds * 1000 >= m.start_ms && seconds * 1000 < m.end_ms - 1000)

export type ApiChapter = { start_ms: number; end_ms: number; title: string }

/** Frame i shows i × interval_ms, on sheet floor(i / (columns × rows)), left to right then top to bottom. */
export type ApiPreviews = { interval_ms: number; tile_width: number; tile_height: number; columns: number; rows: number; frames: number; sheets: string[] }

/** Someone credited on a work (the work itself; empty on a season or an episode). One person may come twice, in two roles. */
export type ApiCredit = { person_id: string; name: string; role: 'actor' | 'director' | 'writer' | 'creator'; character?: string; photo_url: string | null }

/** The same work elsewhere: this server's own (origin null) or a linked server's (ADR 0050). */
export type ApiAlso = { id: string; origin: { link_id: string; peer_name: string; server?: string } | null; level?: 'view' | 'play' | 'copy' }

export type ApiItemDetail = ApiItem & {
  synopsis?: string
  also?: ApiAlso[]
  /** Creators, directors, writers, then actors. */
  credits?: ApiCredit[]
  /** The saga the work belongs to. */
  collection?: { id: string; name: string } | null
  original_title?: string
  /** Minimum age; null when unknown. */
  age_rating?: 'all' | '10' | '12' | '16' | '18' | null
  /** Films and series: YouTube videos and files of the library, in the viewer's order. */
  trailers?: ApiTrailer[]
  editions?: { id: string; label: string | null; versions: ApiVersion[] }[]
  next_episode_id?: string | null
}

type Page = { items: ApiItem[]; next_cursor: string | null }

/* ---------- Small helpers ---------- */

/** Server ids are opaque and prefixed; demo ids are not. */
export const isServerId = (id: string) => /^itm_/.test(id)

/** HSL (degrees, 0..100, 0..100) to #rrggbb: the drawn art takes plain hex colours. */
function hex(h: number, sat: number, l: number) {
  const S = sat / 100
  const L = l / 100
  const k = (n: number) => (n + h / 30) % 12
  const a = S * Math.min(L, 1 - L)
  const f = (n: number) => L - a * Math.max(-1, Math.min(k(n) - 3, Math.min(9 - k(n), 1)))
  return `#${[f(0), f(8), f(4)].map((x) => Math.round(x * 255).toString(16).padStart(2, '0')).join('')}`
}

const hashOf = (id: string) => {
  let h = 2166136261
  for (const c of id) h = Math.imul(h ^ c.charCodeAt(0), 16777619) >>> 0
  return h
}

/**
 * A drawn stand-in, its own for each title (no two films share a sky), while
 * there is no image from a metadata provider or before it loads.
 */
export function artFor(id: string): ArtworkSpec {
  const h = hashOf(id)
  const sky = h % 360
  // The light sits across the wheel from the sky, so every scene has a sunset of its own.
  const light = (sky + 140 + ((h >>> 9) % 80)) % 360
  const spec: ArtworkSpec = {
    seed: id,
    palette: {
      skyTop: hex(sky, 55, 10),
      skyMid: hex((sky + 18) % 360, 38, 28),
      horizon: hex(light, 70, 58),
      glow: hex((light + 12) % 360, 100, 72),
      ridges: [hex((sky + 8) % 360, 40, 24), hex(sky, 42, 15), hex(sky, 45, 7)],
    },
    glowX: 0.22 + ((h >>> 4) % 56) / 100,
  }
  if ((h >>> 12) % 3 === 0) spec.planet = { x: 0.12 + ((h >>> 14) % 76) / 100, y: 0.14, r: 0.12 + ((h >>> 16) % 10) / 100, light: hex((light + 60) % 360, 70, 76), dark: hex((light + 60) % 360, 50, 24) }
  if ((h >>> 18) % 4 === 0) spec.skyline = true
  if ((h >>> 20) % 3 === 1) spec.moon = { x: 0.3 + ((h >>> 22) % 40) / 100, y: 0.16, r: 0.02 }
  return spec
}

/** The page's ambient light for a title without image: the dark of its own sky. */
export const tintFor = (id: string) => hex((hashOf(id) % 360 + 18) % 360, 38, 26)

/**
 * A picture's dominant colour (server), when it can light a page: not near
 * black, not near grey (Interstellar's is #010005: its hue means nothing).
 * Undefined otherwise, and the title's computed tint is used instead.
 */
export function usableTint(c?: string) {
  const m = c?.match(/^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i)
  if (!m) return undefined
  const [r, g, b] = m.slice(1).map((x) => parseInt(x, 16))
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  return max < 36 || max - min < 14 ? undefined : c
}

const pick = (it: { artwork?: ApiArtwork[] }, ...kinds: ApiArtwork['kind'][]) => {
  for (const k of kinds) {
    const a = it.artwork?.find((x) => x.kind === k)
    if (a) return a
  }
  return undefined
}

// i18n-ignore: technical names
const badgeOf: Record<string, TechBadge | undefined> = {
  '2160p': '4K UHD',
  '1080p': '1080p',
  hdr10: 'HDR10',
  hdr10plus: 'HDR10',
  hlg: 'HLG',
  dolby_vision: 'Dolby Vision', // i18n-ignore: brand name
  dolby_atmos: 'Dolby Atmos', // i18n-ignore: brand name
  '5.1': '5.1',
}
export const badges = (list?: string[]): TechBadge[] => [...new Set((list ?? []).map((b) => badgeOf[b]).filter((b): b is TechBadge => !!b))]

/** A film's length: 1 h 52 min, 48 min ('' when unknown). */
export function runtime(ms?: number) {
  return formatRuntime(ms)
}

const extentOf = (it: ApiItem) =>
  it.kind === 'series' ? (it.child_count ? t.catalog.library.seasons(it.child_count) : t.catalog.kinds.series) : runtime(it.duration_ms)

function resumeOf(it: ApiItem): MediaSummary['resume'] {
  const p = it.progress
  if (!p || p.completed || !it.duration_ms || p.position_ms <= 0) return undefined
  const progress = Math.min(1, p.position_ms / it.duration_ms)
  return { label: t.catalog.library.resume, remainingMin: Math.max(1, Math.round((it.duration_ms - p.position_ms) / 60_000)), progress }
}

/* ---------- View models ---------- */

/** An item's title; a season or an episode nothing named, by its number in the reader's language. */
export function itemTitle(it: Pick<ApiItem, 'kind' | 'title' | 'untitled' | 'index_number'>): string {
  if (!it.untitled || it.index_number == null) return it.title
  return it.kind === 'season' ? t.catalog.library.seasonName(it.index_number) : t.catalog.library.episodeName(it.index_number)
}

/** The poster card of the catalogues and shelves. */
export function toPoster(it: ApiItem) {
  const b = badges(it.badges)
  return {
    id: it.id,
    kind: it.kind === 'series' ? ('series' as const) : ('movie' as const),
    title: it.title,
    year: it.year ?? 0,
    genre: it.genres?.[0] ?? '',
    runtime: extentOf(it),
    poster: pick(it, 'poster')?.url,
    tint: usableTint(pick(it, 'poster')?.dominant_color),
    artwork: artFor(it.id),
    shared: it.origin?.peer_name,
    // The same names as the title's header: its HDR format first, else 4K UHD.
    badge: b.find((x) => x === 'Dolby Vision' || x === 'HDR10' || x === 'HLG') ?? (b.includes('4K UHD') ? '4K UHD' : undefined), // i18n-ignore: technical names
  }
}

/** The wide forms (hero, showcase, series card). */
export function toSummary(it: ApiItem & { synopsis?: string }): MediaSummary {
  const bd = pick(it, 'backdrop', 'still', 'thumb')
  return {
    id: it.id,
    kind: it.kind === 'series' ? 'series' : 'movie',
    title: it.title,
    year: it.year ?? 0,
    genres: it.genres ?? [],
    extent: extentOf(it),
    synopsis: it.synopsis ?? '',
    badges: badges(it.badges),
    artwork: artFor(it.id),
    backdrop: bd?.url,
    logo: pick(it, 'logo')?.url,
    focusX: bd?.focus_x,
    tint: usableTint(bd?.dominant_color) ?? usableTint(pick(it, 'poster')?.dominant_color) ?? tintFor(it.id),
    resume: resumeOf(it),
  }
}

/**
 * An entry of "Reprendre" from the server (/me/continue). An episode opens
 * in its series (`parent_id`); without it (an older server), alone.
 */
export function fromContinue(r: ApiResume): ResumeEntry {
  const it = r.item
  const isEpisode = it.kind === 'episode'
  const inSeries = isEpisode && !!r.parent_id && !!r.season_number && !!it.index_number
  const left = Math.max(0, r.duration_ms - r.position_ms)
  // A film: what it is (its year, its genre), the time left being in the card's corner.
  const where = isEpisode && r.season_number && it.index_number ? (it.untitled ? t.catalog.library.episodeOnly(r.season_number, it.index_number) : t.catalog.library.episode(r.season_number, it.index_number, it.title)) : [it.year, it.genres?.[0]].filter(Boolean).join(' · ')
  return {
    id: `r_${it.id}`,
    mediaId: inSeries ? r.parent_id! : it.id,
    season: inSeries ? r.season_number : undefined,
    episode: inSeries ? it.index_number : undefined,
    title: isEpisode ? (r.parent_title ?? itemTitle(it)) : it.title,
    subtitle: where,
    progress: r.up_next || r.duration_ms <= 0 ? 0 : Math.min(1, r.position_ms / r.duration_ms),
    remainingMin: Math.max(1, Math.round(left / 60_000)),
    artwork: artFor(r.parent_id ?? it.id),
    still: pick(it, 'still', 'thumb', 'backdrop')?.url,
    upNext: r.up_next,
  }
}

// i18n-ignore: technical names
export const codec = (c?: string, profile?: string) => codecName(c, profile, t.catalog.library.mp4Text)

/** A track's language in words, whatever form the file tagged it in (fre, fra, fr). */
export const language = (l?: string) => languageName(l)

/** Channels as people say them: 5.1, 7.1, 2.0 (from the layout, else the count). */
const layoutOf: Record<number, string> = { 1: '1.0', 2: '2.0', 6: '5.1', 8: '7.1' }
const channels = (tr: ApiTrack) =>
  tr.channel_layout
    ? tr.channel_layout.replace('(side)', '').replace('stereo', '2.0').replace('mono', '1.0')
    : tr.channels
      ? (layoutOf[tr.channels] ?? t.catalog.library.channels(tr.channels))
      : ''

// i18n-ignore: technical names
const hdrName: Record<string, string> = { hdr10: 'HDR10', hdr10plus: 'HDR10+', hlg: 'HLG', dolby_vision: 'Dolby Vision' }

/** Dolby Atmos, as the analysis reports it (in the track's profile). */
export const isAtmos = (tr: ApiTrack) => /atmos/i.test(tr.profile ?? '')

/**
 * What a track's own title adds to its language, and only that: the French version (VFF, VFQ),
 * original or subtitled version, audio description, commentary. The rest of a file's title
 * (« VFF dts HD-MA @3 692 kb/s (5.1) ») repeats what the analysis already says, or is noise.
 */
function variantOf(label?: string) {
  if (!label) return ''
  // i18n-ignore: release vocabulary
  const tag = label.match(/\b(VFF|VFQ|VFI|VF2|VOSTFR|VOST|VO|VF|AD)\b/i)?.[1]?.toUpperCase()
  if (/comment/i.test(label)) return t.catalog.library.commentary
  return tag ?? ''
}

/** A track's name: its language in words, with what its title adds (« Français (VFF) »); the title alone when untagged. */
export function trackName(tr: ApiTrack) {
  const lang = normLanguage(tr.language) ? language(tr.language) : ''
  if (!lang) return tr.label || language(tr.language)
  const v = variantOf(tr.label)
  return v ? `${lang} (${v})` : lang
}

/** « Français (VFF) · Dolby Digital Plus Atmos 5.1 ». */
export const audioLabel = (tr: ApiTrack) =>
  // i18n-ignore: technical name
  [trackName(tr), [codec(tr.codec, tr.profile), isAtmos(tr) ? 'Atmos' : '', channels(tr)].filter(Boolean).join(' ')].join(' · ')

/**
 * The picture's class from its width and height, as the server does (a 3840×1600 scope film is
 * 4K, a 1920×800 one is 1080p): 2160p, 1080p, 720p, else its height.
 */
export function resolutionOf(w = 0, h = 0) {
  if (w >= 3200 || h >= 1800) return '2160p'
  if (w >= 1700 || h >= 1000) return '1080p'
  if (w >= 1100 || h >= 700) return '720p'
  return h ? `${h}p` : ''
}

export const subtitleLabel = (tr: ApiTrack) => {
  const base = trackName(tr)
  const tags = [tr.forced && t.catalog.library.forced, tr.hearing_impaired && 'SDH', tr.subtitle_format === 'bitmap' && t.catalog.library.bitmap].filter(Boolean)
  return tags.length ? `${base} (${tags.join(', ')})` : base
}

function fileOf(v?: ApiVersion): TitleDetail['file'] {
  const video = v?.video?.[0]
  const size = v?.technical?.size_bytes
  return {
    container: (v?.technical?.container ?? '').toUpperCase().replace('MATROSKA', 'MKV'),
    size: size ? formatBytes(size) : '',
    video: video
      ? [resolutionOf(video.width, video.height), `${codec(video.codec)}${video.profile ? ` ${video.profile}` : ''}`, video.hdr_format && video.hdr_format !== 'none' ? hdrName[video.hdr_format] : '']
          .filter(Boolean)
          .join(' · ')
      : '',
    dimensions: video?.width && video.height ? `${video.width} × ${video.height}` : undefined,
    audio: (v?.audio ?? []).map(audioLabel),
    subtitles: (v?.subtitles ?? []).map(subtitleLabel),
  }
}

/** What the server adds to a title the demo does not have: ids for playback. */
export type ServerTitle = {
  /** Versions of the default edition, best first. */
  versions: ApiVersion[]
  /** Episode item ids, by "season-episode". */
  episodes: Record<string, string>
  /** Where this account stopped, in ms (0: from the start). */
  resumeMs: number
  /** Who made it and who plays in it, in the server's order. */
  people: ApiCredit[]
  collection: { id: string; name: string } | null
  /** Its title in its own language, when it differs from the one shown. */
  originalTitle?: string
  /** The same work elsewhere (ADR 0050). */
  also?: ApiAlso[]
  ageRating?: 'all' | '10' | '12' | '16' | '18' | null
}

export type ServerTitleDetail = TitleDetail & { server: ServerTitle; versionFiles: { id: string; label: string; file: TitleDetail['file'] }[] }

export function toTitleDetail(d: ApiItemDetail, seasons: { n: number; items: ApiItem[] }[] = []): ServerTitleDetail {
  const s = toSummary(d)
  const versions = d.editions?.[0]?.versions ?? []
  const episodes: Record<string, string> = {}
  const se: Season[] = seasons.map(({ n, items }) => ({
    n,
    episodes: items.map((e): Episode => {
      episodes[`${n}-${e.index_number}`] = e.id
      const p = e.progress
      return {
        n: e.index_number ?? 0,
        title: itemTitle(e),
        runtime: runtime(e.duration_ms),
        progress: p ? (p.completed ? 1 : e.duration_ms ? p.position_ms / e.duration_ms : undefined) : undefined,
        focusX: pick(e, 'still', 'thumb')?.focus_x ?? 0.5,
        still: pick(e, 'still', 'thumb')?.url,
      }
    }),
  }))
  return {
    id: d.id,
    kind: d.kind === 'series' ? 'series' : 'movie',
    title: d.title,
    year: d.year ?? 0,
    genres: d.genres ?? [],
    extent: extentOf(d),
    synopsis: d.synopsis ?? '',
    badges: s.badges,
    artwork: artFor(d.id),
    tint: s.tint ?? tintFor(d.id),
    backdrop: s.backdrop,
    backdropKind: pick(d, 'backdrop') ? 'backdrop' : 'still',
    logo: s.logo,
    poster: pick(d, 'poster')?.url,
    focusX: s.focusX,
    resume: s.resume,
    credits: [],
    file: fileOf(versions[0]),
    arrival: versions[0]?.arrival,
    seasons: d.kind === 'series' ? se : undefined,
    trailers: toTrailers(d.trailers, getLocale()),
    server: {
      versions,
      episodes,
      resumeMs: d.progress && !d.progress.completed ? d.progress.position_ms : 0,
      people: d.credits ?? [],
      collection: d.collection ?? null,
      originalTitle: d.original_title && d.original_title !== d.title ? d.original_title : undefined,
      ageRating: d.age_rating ?? null,
      also: d.also,
    },
    versionFiles: versions.map((v) => ({ id: v.id, label: v.label, file: fileOf(v) })),
  }
}

/* ---------- Hooks ---------- */

const signedIn = (s: ReturnType<typeof useServerSession>) => s.state === 'signed_in'

export type ServerCatalogue = { movies: ApiItem[]; series: ApiItem[]; personal: ApiItem[]; complete: boolean }

/**
 * The catalogue on a server: null without a session (pages keep the demo),
 * 'loading' until the first page of each kind. It then grows as the next
 * pages arrive (`complete` false meanwhile): shared by every page through
 * the data layer, read again after a minute.
 */
export function useServerCatalogue(): ServerCatalogue | 'loading' | null {
  const session = useServerSession()
  const on = signedIn(session)
  const kinds = [useResourceIf(on, catalogResource, 'movie'), useResourceIf(on, catalogResource, 'series'), useResourceIf(on, catalogResource, 'personal_video')]
  if (session.state === 'checking') return 'loading'
  if (!on) return null
  // A kind the server failed to give counts as empty (as before), rather than loading forever.
  if (kinds.some((k) => !k.data && k.status !== 'error')) return 'loading'
  const [movies, series, personal] = kinds.map((k) => k.data ?? { items: [], complete: true })
  return { movies: movies.items, series: series.items, personal: personal.items, complete: movies.complete && series.complete && personal.complete }
}

/**
 * What the home shows on a server, each part read for itself and filtered by the server: the newest
 * of each kind (the first page the catalogue pages show too), this server's own newest films, the
 * newest in 4K, the counts from each kind's total, and the linked servers' rows (after, below).
 * Never the whole catalogue: a large library opens the home as fast as a small one.
 */
export type HomeCatalogue = {
  movies: ApiItem[]
  series: ApiItem[]
  ownMovies: ApiItem[]
  fourK: ApiItem[]
  shared: SharedOrigin[]
  counts: { movies: number; series: number; personal: number }
}

const homeQueries = {
  movies: browseQuery({ kind: 'movie' }),
  series: browseQuery({ kind: 'series' }),
  personal: browseQuery({ kind: 'personal_video' }),
  ownMovies: browseQuery({ kind: 'movie', origin: 'mine' }),
  fourK: browseQuery({ quality: '2160p' } satisfies BrowseFilters),
}

export function useHomeCatalogue(): HomeCatalogue | 'loading' | null {
  const session = useServerSession()
  const on = signedIn(session)
  const movies = useResourceIf(on, browseResource, homeQueries.movies)
  const series = useResourceIf(on, browseResource, homeQueries.series)
  const personal = useResourceIf(on, browseResource, homeQueries.personal)
  const ownMovies = useResourceIf(on, browseResource, homeQueries.ownMovies)
  const fourK = useResourceIf(on, browseResource, homeQueries.fourK)
  const shared = useResourceIf(on, sharedOriginsResource)
  if (session.state === 'checking') return 'loading'
  if (!on) return null
  const parts = [movies, series, personal, ownMovies, fourK]
  // A part the server failed to give counts as empty, rather than loading forever.
  if (parts.some((k) => !k.data && k.status !== 'error')) return 'loading'
  const items = (k: { data?: BrowsePage }) => k.data?.items ?? []
  const total = (k: { data?: BrowsePage }) => k.data?.total ?? items(k).length
  return {
    movies: items(movies),
    series: items(series),
    ownMovies: items(ownMovies),
    fourK: items(fourK).filter((it) => it.kind === 'movie' || it.kind === 'series'),
    shared: shared.data ?? [],
    counts: { movies: total(movies), series: total(series), personal: total(personal) },
  }
}

/** Forget the catalogue: after a playback, progress has moved. */
export const refreshCatalogue = () => {
  invalidate(catalogResource)
  invalidate(browseResource)
}

export type TitleState = { state: 'loading' } | { state: 'missing'; reason: string } | { state: 'ok'; title: ServerTitleDetail }

async function loadTitle(id: string) {
  const enc = encodeURIComponent
  const d = await api<ApiItemDetail>(`/api/v1/items/${enc(id)}`)
  let seasons: { n: number; items: ApiItem[] }[] = []
  if (d.kind === 'series') {
    const ss = (await api<Page>(`/api/v1/items/${enc(id)}/children`)).items
    seasons = await Promise.all(ss.map(async (s) => ({ n: s.index_number ?? 0, items: (await api<Page>(`/api/v1/items/${enc(s.id)}/children`)).items })))
  }
  return toTitleDetail(d, seasons)
}

/** One title from the server, with its seasons and episodes, in the data layer: a correction reads it again. */
export const titleResource = resource<[string], ServerTitleDetail>({
  name: 'title',
  fetch: ([id]) => loadTitle(id),
  fresh: 60_000,
  // What a library lists changed (scan, identification, correction, source offline…): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

/** One title from the server, with its seasons and episodes for a series. */
export function useServerTitle(id: string): TitleState {
  const snap = useResourceIf(isServerId(id), titleResource, id)
  if (snap.data) return { state: 'ok', title: snap.data }
  if (snap.status === 'error') {
    const e = snap.error
    return { state: 'missing', reason: e instanceof ApiError && e.status === 404 ? t.catalog.library.notFound : t.catalog.library.noAnswer }
  }
  return { state: 'loading' }
}

/** The full detail of one episode (its versions and tracks), for the player. */
export const episodeDetail = (id: string) => api<ApiItemDetail>(`/api/v1/items/${encodeURIComponent(id)}`)

const titleCache = new Map<string, Promise<ServerTitleDetail | null>>()

/** Several server titles by id (list, history), each fetched once. Ids the server refuses are left out. */
export function useServerTitles(ids: string[]): Record<string, ServerTitleDetail> {
  const [found, setFound] = useState<Record<string, ServerTitleDetail>>({})
  const key = ids.filter(isServerId).join(',')
  useEffect(() => {
    const run = { live: true }
    const wanted = key ? key.split(',') : []
    Promise.all(
      wanted.map((id) => {
        let p = titleCache.get(id)
        if (!p) {
          p = api<ApiItemDetail>(`/api/v1/items/${encodeURIComponent(id)}`)
            .then((d) => toTitleDetail(d))
            .catch(() => null)
          titleCache.set(id, p)
        }
        return p
      }),
    ).then((list) => {
      if (!run.live) return
      const out: Record<string, ServerTitleDetail> = {}
      for (const t of list) if (t) out[t.id] = t
      setFound(out)
    })
    return () => {
      run.live = false
    }
  }, [key])
  return found
}

/** Whether pages should draw the server's data (signed in) rather than the demo. */
export function useOnServer() {
  return useServerSession().state === 'signed_in'
}

/** Where frame `i` of a version's seek-bar images is: its sheet, and its offset on it in pixels. */
export function previewFrame(p: ApiPreviews, positionMs: number) {
  const i = Math.max(0, Math.min(p.frames - 1, Math.floor(positionMs / p.interval_ms)))
  const perSheet = p.columns * p.rows
  const n = i % perSheet
  return { sheet: p.sheets[Math.floor(i / perSheet)], x: (n % p.columns) * p.tile_width, y: Math.floor(n / p.columns) * p.tile_height, width: p.tile_width, height: p.tile_height }
}
