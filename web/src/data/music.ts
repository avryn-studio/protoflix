/*
 * Music library (synthetic demo data). The artists and albums are
 * fictional: the demo ships no real music artwork, so covers are drawn
 * by AlbumCover from each album's palette and motif. Audio formats are
 * what the analysis would report for those files.
 */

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
  /** Server tracks: the track's own artist (a compilation's differ from the album's). */
  artist?: string
  /** Server tracks: the file is there (a missing one is shown, not played). */
  available?: boolean
  disc?: number
  /** Playlist tracks: the album each comes from, and its cover. */
  album?: string
  albumId?: string
  cover?: string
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

const raw: Omit<Album, 'tracks'>[] = [
  { id: 'al_satellites', title: 'Satellites', artist: 'Lumen Drift', year: 2023, genre: 'Électronique', format: 'FLAC 24 bits · 96 kHz', hiRes: true, palette: ['#0f2a33', '#f08a4b', '#3fb6b0'], motif: 'orb', addedDaysAgo: 1 },
  { id: 'al_heures', title: 'Les heures bleues', artist: 'Clara Vey', year: 2021, genre: 'Chanson', format: 'FLAC 16 bits · 44,1 kHz', hiRes: false, palette: ['#1d2b5a', '#e9e4d8', '#6f8fd8'], motif: 'type', addedDaysAgo: 3 },
  { id: 'al_lowtide', title: 'Low Tide', artist: 'Northbound Static', year: 2022, genre: 'Rock indé', format: 'FLAC 16 bits · 44,1 kHz', hiRes: false, palette: ['#e8dcc4', '#c4472f', '#23211f'], motif: 'bands', addedDaysAgo: 4 },
  { id: 'al_nocturnes', title: 'Nocturnes', artist: 'Ilan Moreau Trio', year: 2019, genre: 'Jazz', format: 'FLAC 24 bits · 96 kHz', hiRes: true, palette: ['#14110f', '#d9a441', '#5a4632'], motif: 'grid', addedDaysAgo: 6 },
  { id: 'al_papermoons', title: 'Paper Moons', artist: 'Saya', year: 2024, genre: 'Pop', format: 'FLAC 16 bits · 44,1 kHz', hiRes: false, palette: ['#f3c6c8', '#7b3f8c', '#fff4e8'], motif: 'wave', addedDaysAgo: 8 },
  { id: 'al_neon', title: 'Neon Avenue', artist: 'Mirage Club', year: 2020, genre: 'Synthwave', format: 'FLAC 16 bits · 44,1 kHz', hiRes: false, palette: ['#160b2e', '#ff4fa3', '#41d1ff'], motif: 'bands', addedDaysAgo: 10 },
  { id: 'al_variations', title: 'Variations', artist: 'Ensemble Aurore', year: 2018, genre: 'Classique', format: 'FLAC 24 bits · 192 kHz', hiRes: true, palette: ['#f2efe6', '#1f3b4d', '#b08d57'], motif: 'rings', addedDaysAgo: 12 },
  { id: 'al_kyokai', title: 'Kyōkai', artist: 'Kōji Hara', year: 2023, genre: 'Ambient', format: 'FLAC 24 bits · 48 kHz', hiRes: true, palette: ['#0b1416', '#9fc7b8', '#2f5d5a'], motif: 'orb', addedDaysAgo: 15 },
  { id: 'al_soleil', title: 'Soleil de minuit', artist: 'Bel Canto Social', year: 2022, genre: 'Soul', format: 'FLAC 16 bits · 44,1 kHz', hiRes: false, palette: ['#3b1208', '#ffb347', '#e0532b'], motif: 'type', addedDaysAgo: 18 },
  { id: 'al_firelight', title: 'Firelight', artist: 'The Quiet Engines', year: 2021, genre: 'Folk', format: 'FLAC 16 bits · 44,1 kHz', hiRes: false, palette: ['#2a2f23', '#e7d3a1', '#a3643a'], motif: 'wave', addedDaysAgo: 22 },
  { id: 'al_parallels', title: 'Parallels', artist: 'Atlas Fade', year: 2024, genre: 'Électronique', format: 'FLAC 24 bits · 48 kHz', hiRes: true, palette: ['#e9ecef', '#111418', '#ff5a36'], motif: 'grid', addedDaysAgo: 26 },
  { id: 'al_ete', title: 'Été indien', artist: 'Margot & les Lucioles', year: 2020, genre: 'Chanson', format: 'FLAC 16 bits · 44,1 kHz', hiRes: false, palette: ['#f6d77a', '#2d4a3e', '#e86a4a'], motif: 'rings', addedDaysAgo: 31 },
]

export const albums: Album[] = raw.map((a, i) => ({ ...a, tracks: tracksFor(i + 3, 8 + ((i * 3) % 5)) }))

export const albumById = (id: string) => albums.find((a) => a.id === id)

export const artists = [...new Set(albums.map((a) => a.artist))].map((name) => {
  const own = albums.filter((a) => a.artist === name)
  return { name, albums: own, genre: own[0].genre }
})

export const playlists: Playlist[] = [
  { id: 'pl_fav', title: 'Titres favoris', detail: '42 titres', albums: ['al_satellites', 'al_heures', 'al_nocturnes', 'al_soleil'] },
  { id: 'pl_focus', title: 'Concentration', detail: '3 h 12 min', albums: ['al_kyokai', 'al_variations', 'al_nocturnes', 'al_parallels'] },
  { id: 'pl_night', title: 'Route de nuit', detail: '2 h 05 min', albums: ['al_neon', 'al_satellites', 'al_lowtide', 'al_parallels'] },
  { id: 'pl_sunday', title: 'Dimanche matin', detail: '1 h 48 min', albums: ['al_firelight', 'al_ete', 'al_papermoons', 'al_heures'] },
]

/** Recently played, most recent first. */
export const recentlyPlayed = ['al_nocturnes', 'al_satellites', 'al_papermoons', 'al_variations', 'al_lowtide', 'al_kyokai'].map(
  (id) => albumById(id)!,
)
