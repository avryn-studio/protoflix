import { Clapperboard, FileDown, FolderLock, Link2, Magnet, Tv, Upload } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { downloadFailure, downloadRetrying } from '../../api/errors'
import { seenAt } from './hosts'
import { libraries } from '../../data/mock'
import { art } from '../../design/scenes'
import type { ArtworkSpec } from '../../data/types'
import { formatBytes, formatRate, formatRuntime, t } from '../../i18n'
import type { ApiDownload, ApiDownloadGuess } from '../../lib/downloads'
import type { Identified } from './identify'

/*
 * What the downloads page draws (lot F5): one card shape for the server's
 * queue and the demo's, the labels and formats, and the demo's own queue
 * with the clock that moves it (no server there).
 */

export type Kind = 'url' | 'magnet' | 'torrent_file' | 'upload'
export type State = 'queued' | 'caching' | 'downloading' | 'paused' | 'extracting' | 'importing' | 'completed' | 'failed'

export type Item = {
  id: string
  name: string
  kind: Kind
  /** Where it comes from, as shown on the card (domain, or the torrent's name). */
  source: string
  /** Routed through the debrid service rather than fetched directly. */
  via?: 'debrid' | 'client'
  /** Debrid side: share of the file already on Mega-Debrid's servers. */
  cached?: number
  /** Demo: Mega-Debrid rejects the link at this point of caching, the download goes direct. */
  rejectAt?: number
  /** Shown on the card when something changed on the way (e.g. fallback to direct). */
  note?: string
  /** The viewer's choice among the matches, when the best one was wrong. */
  pick?: string
  destination: string
  owner: string
  sizeMb: number
  progress: number
  rateMbps: number
  /** Last speeds, for the card's own curve. */
  history: number[]
  peers?: number
  /** Held back for what someone is watching (ADR 0068). */
  slowed?: boolean
  state: State
  error?: string
  /** A download on the real server (no demo extras such as watching while it downloads). */
  live?: boolean
  /** The destination's name, for server libraries. */
  destLabel?: string
  /** Waits for its owner to say whether it is a film or a series (ADR 0036). */
  choice?: boolean
  /** Waits for its album to be named (needs_album). */
  album?: boolean
  /** The work its file became waits to be identified (administrators). */
  identify?: { itemId: string; title: string }
  /** The work its file became in the catalogue (server), with its picture; gone: its file was deleted since. */
  work?: { itemId: string; kind: string; title: string; image?: string; gone?: boolean }
  /** What the server found from the name when it was added, before any file (its picture a server path). */
  guess?: ApiDownloadGuess
  /** needs_album: the artist and album the server proposes. */
  albumHint?: { artist: string; album: string }
  /** The file's server refused more connections: how many it takes at once. */
  sourceConnections?: number
  /** The debrided link's host, as Mega-Debrid names it. */
  hoster?: string
  /** Mega-Debrid had no server for the host: it asks again by itself later. */
  waitsForHost?: boolean
}

/** A server download, shaped for the cards. Rates are bytes per second there. */
export const fromServer =
  (history: Record<string, number[]>, libName: Record<string, string>) =>
  (d: ApiDownload): Item => ({
    destLabel: libName[d.destination_library_id],
    id: d.id,
    name: d.name,
    kind: d.source_kind,
    source:
      d.route === 'debrid'
        ? d.source_kind === 'magnet'
          ? t.downloads.source.debridMagnet
          : d.source_kind === 'torrent_file'
          ? t.downloads.source.debridTorrent
          : d.hoster
            ? t.downloads.source.debridFrom(d.hoster)
            : t.downloads.source.debridHost
        : d.route === 'client'
          ? t.downloads.source.client
          : d.source_kind === 'magnet'
            ? t.downloads.source.magnet
            : d.source_kind === 'torrent_file'
            ? t.downloads.source.torrent
            : d.source_kind === 'upload'
              ? t.downloads.source.upload
              : t.downloads.source.direct,
    via: d.route === 'debrid' ? 'debrid' : d.route === 'client' ? 'client' : undefined,
    cached: d.cached_ratio ?? (d.route === 'debrid' ? 1 : undefined),
    hoster: d.hoster,
    sourceConnections: d.source_connections,
    waitsForHost: !!d.retry_at || undefined,
    note: d.retry_at ? t.downloads.waitsForHost(d.hoster ?? '', seenAt(d.retry_at)) : d.error?.code === 'retrying' ? downloadRetrying() : d.state === 'caching' && d.error?.code === 'debrid_no_source' ? t.downloads.card.noSource : d.imported_as ? t.downloads.filedAs(d.imported_as) : undefined,
    destination: d.destination_library_id,
    owner: d.owner_id,
    sizeMb: (d.bytes_total ?? d.bytes_done) / 1e6,
    progress: d.progress,
    rateMbps: d.rate_bps / 1e6,
    peers: d.peers ?? undefined,
    slowed: d.slowed || undefined,
    history: (history[d.id] ?? []).map((b) => b / 1e6),
    state: d.state,
    choice: d.error?.code === 'needs_choice' || undefined,
    album: d.error?.code === 'needs_album' || undefined,
    identify: d.identify ? { itemId: d.identify.item_id, title: d.identify.title } : undefined,
    work: d.work ? { itemId: d.work.item_id, kind: d.work.kind, title: d.work.title, image: d.work.image, gone: d.work.gone } : undefined,
    guess: d.guess,
    albumHint: d.album_hint,
    error: d.error && !d.retry_at && !['retrying', 'needs_choice', 'needs_album'].includes(d.error.code) ? downloadFailure(d.error) : undefined,
    live: true,
  })



const kindIcons: Record<Kind, LucideIcon> = { url: Link2, magnet: Magnet, torrent_file: FileDown, upload: Upload }

/** A kind's label and icon; the label is read when called (the language shown now). */
export const kindMeta = (k: Kind): { label: string; icon: LucideIcon } => ({ label: t.downloads.kinds[k], icon: kindIcons[k] })

export const stateLabel = (s: State) => t.downloads.states[s]

export const destIcon: Record<string, LucideIcon> = { private: FolderLock, lib_films: Clapperboard, lib_series: Tv }

export const presets = Object.values(art)
export const artFor = (id: string) => ({ ...presets[id.charCodeAt(id.length - 1) % presets.length], seed: `dl-${id}` }) as ArtworkSpec

export const seedHistory = (base: number) => Array.from({ length: 24 }, (_, i) => Math.max(0, base + Math.sin(i * 0.7) * base * 0.25))

/* Demo queue: open films distributed freely by their authors (Blender Foundation). A function: its texts follow the language. */
/** The demo's queue; none in a build without the demo (vite.config.ts). */
export const seed = (): Item[] => !(import.meta.env.VITE_DEMO === 'true') ? [] : [
  { id: 'd1', name: 'Big.Buck.Bunny.2008.2160p.60fps.WEB-DL.x265-BLENDER', kind: 'magnet', source: t.downloads.source.oneFileMagnet, via: 'debrid', cached: 1, destination: 'lib_films', owner: 'p1', sizeMb: 10240, progress: 0.34, rateMbps: 46, history: seedHistory(46), state: 'downloading' },
  // Not in the public demo (protoflix.club/essayer/): works nobody may show there.
  ...(import.meta.env.VITE_DEMO_OPEN === 'true' ? [] : [
  { id: 'd10', name: 'Dune.Part.Two.2024.2160p.UHD.BluRay.REMUX.DV.HDR.TrueHD.Atmos-FRAMESTOR', kind: 'magnet', source: t.downloads.source.oneFileMagnet, via: 'debrid', cached: 1, destination: 'lib_films', owner: 'p1', sizeMb: 78000, progress: 0.18, rateMbps: 52, history: seedHistory(52), state: 'downloading' },
  // i18n-ignore: host or file names (demo data)
  { id: 'd11', name: 'Severance.S02E01.2160p.ATVP.WEB-DL.DV.H265-FLUX.mkv', kind: 'url', source: '1fichier.com', via: 'debrid', cached: 1, destination: 'lib_series', owner: 'p1', sizeMb: 6800, progress: 0.71, rateMbps: 38, history: seedHistory(38), state: 'downloading' },
  // i18n-ignore: host or file names (demo data)
  { id: 'd12', name: 'Daft.Punk-Random.Access.Memories-24BIT-WEB-FLAC-2013-MOD.zip', kind: 'url', source: '1fichier.com', via: 'debrid', cached: 1, destination: 'private', owner: 'p1', sizeMb: 1240, progress: 0.46, rateMbps: 31, history: seedHistory(31), state: 'downloading' },
  ] satisfies Item[]),
  // i18n-ignore: host or file names (demo data)
  { id: 'd8', name: 'Elephants.Dream.2006.1080p.BluRay.x264-ORANGE.torrent', kind: 'torrent_file', source: 'elephants-dream.torrent', via: 'debrid', cached: 0.42, destination: 'lib_films', owner: 'p1', sizeMb: 2700, progress: 0, rateMbps: 0, history: [], state: 'caching' },
  // i18n-ignore: host or file names (demo data)
  { id: 'd9', name: 'Conference.Exoplanetes.2023.1080p.WEB-DL.mkv', kind: 'url', source: import.meta.env.VITE_DEMO_OPEN === 'true' ? 'fichiers.example.org' : 'uptobox.com', via: 'debrid', cached: 0.12, rejectAt: 0.3, destination: 'private', owner: 'p1', sizeMb: 1900, progress: 0, rateMbps: 0, history: [], state: 'caching' },
  // i18n-ignore: host or file names (demo data)
  { id: 'd2', name: 'Conference.Le.Ciel.Nocturne.2022.1080p.mkv', kind: 'url', source: 'archive.example.org', destination: 'private', owner: 'p1', sizeMb: 2380, progress: 0.62, rateMbps: 18.4, history: seedHistory(18), state: 'downloading' },
  // i18n-ignore: host or file names (demo data)
  { id: 'd3', name: 'Sintel.2010.2160p.REMUX.HEVC-DURIAN.torrent', kind: 'torrent_file', source: 'sintel.torrent', destination: 'lib_films', owner: 'p2', sizeMb: 5120, progress: 1, rateMbps: 0, history: seedHistory(9), peers: 18, state: 'importing' },
  // i18n-ignore: host or file names (demo data)
  { id: 'd5', name: 'Tears.of.Steel.2012.4K.HDR.mov', kind: 'url', source: 'media.example.org', destination: 'lib_films', owner: 'p1', sizeMb: 6200, progress: 0.08, rateMbps: 0, history: [], state: 'failed', error: t.downloads.demoForbidden },
  // i18n-ignore: host or file names (demo data)
  { id: 'd6', name: 'Oceans.Documentaire.2009.1080p.mkv', kind: 'url', source: 'archive.example.org', destination: 'lib_series', owner: 'p1', sizeMb: 3400, progress: 0, rateMbps: 0, history: [], state: 'queued' },
  // i18n-ignore: host or file names (demo data)
  { id: 'd4', name: 'Vacances.Bretagne.2024.zip', kind: 'url', source: 'partage.example.org', destination: 'private', owner: 'p1', sizeMb: 1840, progress: 1, rateMbps: 0, history: [], state: 'completed' },
  { id: 'd7', name: 'Cosmos.Laundromat.2015.1080p.WEB-DL.x264-GOOSEBERRY', kind: 'magnet', source: t.downloads.source.oneFileMagnet, via: 'debrid', cached: 1, destination: 'lib_films', owner: 'p1', sizeMb: 3900, progress: 1, rateMbps: 0, history: [], state: 'completed' },
]

export const detect = (s: string): Kind | null => (/^magnet:\?/i.test(s) ? 'magnet' : /^https?:\/\/\S+\.\S+/i.test(s) ? 'url' : null)
/** A size given in megabytes (the server's are bytes / 1e6). */
export const size = (mb: number) => formatBytes(mb * 1e6)
/** A rate in megabytes per second. */
export const rate = (r: number) => formatRate(r)
/** What is left of a download: « 1 h 05 min », « 12 min », « 40 s ». */
export const duration = (s: number) => (s > 60 ? formatRuntime(s * 1000) : t.units.seconds(Math.max(1, Math.round(s))))
export const destName = (d: string) => (d === 'private' ? t.downloads.page.myLibrary : (libraries.find((l) => l.id === d)?.name ?? t.downloads.library))

/** Real title from recognition, with the episode when there is one. */
export const displayTitle = (m: Identified) => {
  const ep = m.parsed.season !== undefined ? ` · S${String(m.parsed.season).padStart(2, '0')}E${String(m.parsed.episode ?? 0).padStart(2, '0')}` : ''
  if (m.match?.kind === 'music') return m.match.by ? `${m.match.by} · ${m.match.title}` : m.match.title
  if (m.parsed.kind === 'music') return `${m.parsed.artist ? `${m.parsed.artist} · ` : ''}${m.parsed.title}`
  return m.match ? `${m.match.title}${ep}` : `${m.parsed.title || m.parsed.raw}${ep}`
}


/** Bytes are moving: fetched, or taken out of an archive. Both have a rate and a time left. */
export const moving = (s: State) => s === 'downloading' || s === 'extracting'

/** An archive has one more stage: its files taken out (ADR 0035). Its name says so before the server does. */
const archive = (i: Item) => i.state === 'extracting' || /\.(zip|rar)$/i.test(i.name)

export const baseSteps = (i?: Item) => {
  const s = t.downloads.steps
  return i && archive(i) ? [s.download, s.extract, s.check, s.import, s.analysis] : [s.download, s.check, s.import, s.analysis]
}
/** Debrid and client transfers have one more stage, first: the service or client fetching the file. */
export const stepsOf = (i: Item) =>
  i.via === 'debrid' ? ['Mega-Debrid', ...baseSteps(i)] : i.via === 'client' ? [t.downloads.steps.client, ...baseSteps(i)] : baseSteps(i)
export const stepIndex = (i: Item) => {
  const shift = (i.via ? 1 : 0) + (archive(i) ? 1 : 0)
  if (i.state === 'caching' || i.waitsForHost) return 0
  if (i.state === 'completed') return 4 + shift
  if (i.state === 'importing') return 3 + shift
  if (i.state === 'extracting') return shift
  if (i.state === 'failed') return -1
  return i.via ? 1 : 0
}

/* ---------- The demo's engine ---------- */

/**
 * One tick of the demo queue (every 1.2 s): debrid caching first, active
 * downloads advance within the cap, then the import. Mega-Debrid may turn a
 * link down mid-way (rejectAt): the download goes direct, as on a server.
 */
export function advanceDemo(list: Item[], cap: number): Item[] {
  return list.map((i) => {
    if (i.state === 'caching' && i.rejectAt !== undefined && (i.cached ?? 0) >= i.rejectAt) {
      return { ...i, via: undefined, cached: undefined, rejectAt: undefined, state: 'downloading' as State, rateMbps: 9, history: [9], note: t.downloads.debridRejected }
    }
    if (i.state === 'caching') {
      const cached = Math.min(1, (i.cached ?? 0) + 0.04)
      return cached >= 1 ? { ...i, cached: 1, state: 'downloading' as State, rateMbps: 42, history: [42] } : { ...i, cached }
    }
    if (i.state === 'downloading') {
      const active = list.filter((x) => x.state === 'downloading').length
      const ceiling = cap ? cap / active : Infinity
      const r = Math.min(ceiling, Math.max(1, i.rateMbps + (Math.random() - 0.5) * 3))
      const progress = Math.min(1, i.progress + (r / i.sizeMb) * 1.2)
      const history = [...i.history.slice(-23), r]
      return progress >= 1 ? { ...i, progress: 1, rateMbps: 0, history, state: 'importing' as State } : { ...i, progress, rateMbps: r, history }
    }
    if (i.state === 'importing' && Math.random() < 0.08) return { ...i, state: 'completed' as State }
    if (i.state === 'queued' && list.filter((x) => x.state === 'downloading').length < 3) return { ...i, state: 'downloading' as State, rateMbps: 12, history: [12] }
    return i
  })
}

/** A demo action on one download. */
export function actDemo(list: Item[], id: string, a: 'pause' | 'resume' | 'cancel' | 'retry'): Item[] {
  if (a === 'cancel') return list.filter((i) => i.id !== id)
  return list.map((i) =>
    i.id !== id ? i : a === 'pause' ? { ...i, state: 'paused', rateMbps: 0 } : a === 'resume' ? { ...i, state: 'downloading', rateMbps: 8 } : { ...i, state: 'queued', error: undefined },
  )
}

export const pauseAllDemo = (list: Item[]): Item[] => list.map((i) => (i.state === 'downloading' || i.state === 'caching' ? { ...i, state: 'paused', rateMbps: 0 } : i))
export const resumeAllDemo = (list: Item[]): Item[] =>
  list.map((i) => (i.state === 'paused' ? { ...i, state: i.via === 'debrid' && (i.cached ?? 0) < 1 ? 'caching' : 'downloading', rateMbps: 8 } : i))
