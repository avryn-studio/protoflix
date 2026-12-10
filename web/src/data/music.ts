/*
 * Music library (synthetic demo data). The artists and albums are
 * fictional: the demo ships no real music artwork, so covers are drawn
 * by AlbumCover from each album's palette and motif. Audio formats are
 * what the analysis would report for those files.
 */
import { formatNumber, formatRuntime, t } from '../i18n'
import { perLocale, say } from './localized'

export type CoverMotif = 'orb' | 'bands' | 'grid' | 'wave' | 'rings' | 'type'

export type Track = {
  n: number
  title: string
  /** Seconds. */
  duration: number
  /** Server tracks: what a playback session is opened on. */
  id?: string
  /** A song read straight from this address, without a session: a passing song of YouTube Music (ADR 0051). */
  url?: string
  /** A passing song: its YouTube video, for its lyrics. */
  videoId?: string
  /** Server tracks: the track's own artist (a compilation's differ from the album's). */
  artist?: string
  /** Server tracks: the file is there (a missing one is shown, not played). */
  available?: boolean
  disc?: number
  /** Playlist tracks: the album each comes from, and its cover. */
  album?: string
  albumId?: string
  cover?: string
  /** A song of the server's queue: why the radio chose it, ready to show (ADR 0057). */
  reason?: string
  /** Server tracks: the ReplayGain to play it at, in dB (the album's within its album); none when the file says nothing. */
  gain?: number
}

export type Album = {
  id: string
  title: string
  artist: string
  year: number
  genre: string
  /** As analysed: codec, bit depth, sample rate. */
  format: string
  hiRes: boolean
  palette: [string, string, string]
  motif: CoverMotif
  tracks: Track[]
  addedDaysAgo: number
  /** Server albums: the cover's address (404 when the album has none), the artist's id, totals known before the tracks. */
  cover?: string
  artistId?: string
  server?: { trackCount: number; durationMs: number }
  /** A playlist played as an album: where « now playing » leads. */
  href?: string
}

export type Playlist = {
  id: string
  title: string
  detail: string
  albums: string[]
}

const titles = [
  'Ouverture', 'Lignes de fuite', 'Signal faible', 'Marée basse', 'Après la pluie', 'Phosphènes', 'Nuit claire',
  'Les quais', 'Satellite', 'Ce qui reste', 'Sous la surface', 'Lumière d’hiver', 'Aller simple', 'Échos',
  'Vertige', 'Ciel ouvert', 'Interlude', 'Dernier métro', 'Grand large', 'Rêve éveillé', 'Basse fréquence',
  'Horizon', 'Poussière d’or', 'Fin de partie', 'Lisière', 'Contre-jour', 'Silence radio', 'Retour',
]

function tracksFor(seed: number, count: number): Track[] {
  return Array.from({ length: count }, (_, i) => ({
    n: i + 1,
    title: titles[(seed * 7 + i * 5) % titles.length],
    duration: 150 + ((seed * 53 + i * 97) % 190),
  }))
}

/* Genres and formats said in the interface's language (data/localized.ts); the invented works keep their own titles. */
const genres = () => ({
  electronic: say('Électronique', 'Electronic'),
  chanson: say('Chanson', 'Chanson'),
  indie: say('Rock indé', 'Indie rock'),
  jazz: 'Jazz',
  pop: 'Pop',
  synthwave: 'Synthwave',
  classical: say('Classique', 'Classical'),
  ambient: 'Ambient',
  soul: 'Soul',
  folk: 'Folk',
})
/** « FLAC 24 bits · 96 kHz », as the analysis reports a file. */
const flac = (bits: number, khz: number) => `FLAC ${t.catalog.music.bits(bits)} · ${t.catalog.music.khz(formatNumber(khz, 1))}`

const raw = (): Omit<Album, 'tracks'>[] => {
  const g = genres()
  return [
    { id: 'al_satellites', title: 'Satellites', artist: 'Lumen Drift', year: 2023, genre: g.electronic, format: flac(24, 96), hiRes: true, palette: ['#0f2a33', '#f08a4b', '#3fb6b0'], motif: 'orb', addedDaysAgo: 1 },
    { id: 'al_heures', title: 'Les heures bleues', artist: 'Clara Vey', year: 2021, genre: g.chanson, format: flac(16, 44.1), hiRes: false, palette: ['#1d2b5a', '#e9e4d8', '#6f8fd8'], motif: 'type', addedDaysAgo: 3 },
    { id: 'al_lowtide', title: 'Low Tide', artist: 'Northbound Static', year: 2022, genre: g.indie, format: flac(16, 44.1), hiRes: false, palette: ['#e8dcc4', '#c4472f', '#23211f'], motif: 'bands', addedDaysAgo: 4 },
    { id: 'al_nocturnes', title: 'Nocturnes', artist: 'Ilan Moreau Trio', year: 2019, genre: g.jazz, format: flac(24, 96), hiRes: true, palette: ['#14110f', '#d9a441', '#5a4632'], motif: 'grid', addedDaysAgo: 6 },
    { id: 'al_papermoons', title: 'Paper Moons', artist: 'Saya', year: 2024, genre: g.pop, format: flac(16, 44.1), hiRes: false, palette: ['#f3c6c8', '#7b3f8c', '#fff4e8'], motif: 'wave', addedDaysAgo: 8 },
    { id: 'al_neon', title: 'Neon Avenue', artist: 'Mirage Club', year: 2020, genre: g.synthwave, format: flac(16, 44.1), hiRes: false, palette: ['#160b2e', '#ff4fa3', '#41d1ff'], motif: 'bands', addedDaysAgo: 10 },
    { id: 'al_variations', title: 'Variations', artist: 'Ensemble Aurore', year: 2018, genre: g.classical, format: flac(24, 192), hiRes: true, palette: ['#f2efe6', '#1f3b4d', '#b08d57'], motif: 'rings', addedDaysAgo: 12 },
    { id: 'al_kyokai', title: 'Kyōkai', artist: 'Kōji Hara', year: 2023, genre: g.ambient, format: flac(24, 48), hiRes: true, palette: ['#0b1416', '#9fc7b8', '#2f5d5a'], motif: 'orb', addedDaysAgo: 15 },
    { id: 'al_soleil', title: 'Soleil de minuit', artist: 'Bel Canto Social', year: 2022, genre: g.soul, format: flac(16, 44.1), hiRes: false, palette: ['#3b1208', '#ffb347', '#e0532b'], motif: 'type', addedDaysAgo: 18 },
    { id: 'al_firelight', title: 'Firelight', artist: 'The Quiet Engines', year: 2021, genre: g.folk, format: flac(16, 44.1), hiRes: false, palette: ['#2a2f23', '#e7d3a1', '#a3643a'], motif: 'wave', addedDaysAgo: 22 },
    { id: 'al_parallels', title: 'Parallels', artist: 'Atlas Fade', year: 2024, genre: g.electronic, format: flac(24, 48), hiRes: true, palette: ['#e9ecef', '#111418', '#ff5a36'], motif: 'grid', addedDaysAgo: 26 },
    { id: 'al_ete', title: 'Été indien', artist: 'Margot & les Lucioles', year: 2020, genre: g.chanson, format: flac(16, 44.1), hiRes: false, palette: ['#f6d77a', '#2d4a3e', '#e86a4a'], motif: 'rings', addedDaysAgo: 31 },
  ]
}

export const albums: Album[] = perLocale(() => raw().map((a, i) => ({ ...a, tracks: tracksFor(i + 3, 8 + ((i * 3) % 5)) })))

export const albumById = (id: string) => albums.find((a) => a.id === id)

export const artists = perLocale(() =>
  [...new Set(albums.map((a) => a.artist))].map((name) => {
    const own = albums.filter((a) => a.artist === name)
    return { name, albums: own, genre: own[0].genre }
  }),
)

const MIN = 60_000

export const playlists: Playlist[] = perLocale(() => [
  { id: 'pl_fav', title: say('Titres favoris', 'Favorite tracks'), detail: t.catalog.music.tracks(42), albums: ['al_satellites', 'al_heures', 'al_nocturnes', 'al_soleil'] },
  { id: 'pl_focus', title: say('Concentration', 'Focus'), detail: formatRuntime(192 * MIN), albums: ['al_kyokai', 'al_variations', 'al_nocturnes', 'al_parallels'] },
  { id: 'pl_night', title: say('Route de nuit', 'Night drive'), detail: formatRuntime(125 * MIN), albums: ['al_neon', 'al_satellites', 'al_lowtide', 'al_parallels'] },
  { id: 'pl_sunday', title: say('Dimanche matin', 'Sunday morning'), detail: formatRuntime(108 * MIN), albums: ['al_firelight', 'al_ete', 'al_papermoons', 'al_heures'] },
])

/** Recently played, most recent first. */
export const recentlyPlayed = perLocale(() => ['al_nocturnes', 'al_satellites', 'al_papermoons', 'al_variations', 'al_lowtide', 'al_kyokai'].map((id) => albumById(id)!))
