import type {
  ActivityPoint,
  ArtworkSpec,
  Job,
  Library,
  MediaSummary,
  PlaybackSession,
  ResumeEntry,
  ServerHealth,
} from './types'

export { art } from '../design/scenes'
import { art } from '../design/scenes'

/* ---------------- Catalogue ---------------- */

export const featured: MediaSummary[] = [
  {
    id: 'm_mandalorian',
    kind: 'series',
    title: 'The Mandalorian',
    year: 2019,
    genres: ['Science-fiction', 'Western'],
    extent: '3 saisons',
    synopsis:
      "Après la chute de l'Empire, un chasseur de primes solitaire accepte un contrat qui va le lier à un mystérieux enfant que toute la galaxie convoite.",
    badges: ['4K UHD', 'HDR10', 'Dolby Vision', 'Dolby Atmos'],
    artwork: art.frontier,
    backdrop: 'mandalorian-backdrop',
    logo: 'mandalorian-logo',
    tint: '#56817a',
    resume: { label: 'S2 Ép. 3', remainingMin: 24, progress: 0.38 },
    focusX: 0.6,
  },
  {
    id: 'm_dune2',
    kind: 'movie',
    title: 'Dune : Deuxième partie',
    year: 2024,
    genres: ['Science-fiction', 'Aventure'],
    extent: '2 h 46 min',
    synopsis:
      'Paul Atréides rejoint les Fremen du désert d’Arrakis et doit choisir entre l’amour et le destin d’un univers qu’il pressent au bord de la guerre sainte.',
    badges: ['4K UHD', 'Dolby Vision', 'Dolby Atmos'],
    artwork: art.frontierDune,
    backdrop: 'dune2-backdrop',
    logo: 'dune2-logo',
    tint: '#ef8d2f',
    focusX: 0.5,
  },
  {
    id: 'm_br2049',
    kind: 'movie',
    title: 'Blade Runner 2049',
    year: 2017,
    genres: ['Science-fiction', 'Thriller'],
    extent: '2 h 44 min',
    synopsis:
      'Trente ans après les événements du premier film, un blade runner exhume un secret enfoui capable de faire basculer ce qui reste de la société.',
    badges: ['4K UHD', 'HDR10', 'Dolby Atmos'],
    artwork: art.nexus,
    backdrop: 'br2049-backdrop',
    logo: 'br2049-logo',
    tint: '#9d4936',
    focusX: 0.55,
  },
  {
    id: 'm_interstellar',
    kind: 'movie',
    title: 'Interstellar',
    year: 2014,
    genres: ['Science-fiction', 'Drame'],
    extent: '2 h 49 min',
    synopsis:
      'Alors que la Terre se meurt, un ancien pilote franchit un trou de ver avec une poignée d’explorateurs pour trouver un nouveau foyer à l’humanité.',
    badges: ['4K UHD', 'HDR10', '5.1'],
    artwork: art.abysses,
    backdrop: 'interstellar-backdrop',
    logo: 'interstellar-logo',
    tint: '#c27a8c',
    resume: { label: 'Film', remainingMin: 72, progress: 0.57 },
    focusX: 0.7,
  },
  {
    id: 'm_arcane',
    kind: 'series',
    title: 'Arcane',
    year: 2021,
    genres: ['Animation', 'Action'],
    extent: '2 saisons',
    synopsis:
      'Entre la cité brillante de Piltover et les bas-fonds de Zaun, deux sœurs que tout oppose se retrouvent au cœur d’une guerre de technologies et de convictions.',
    badges: ['4K UHD', 'HDR10', '5.1'],
    artwork: art.arcanis,
    backdrop: 'arcane-backdrop',
    logo: 'arcane-logo',
    tint: '#4475ac',
    focusX: 0.62,
  },
]

export const resume: ResumeEntry[] = [
  {
    id: 'r1',
    mediaId: 'm_tlou',
    title: 'The Last of Us',
    subtitle: 'S1 Ép. 3 · Long, Long Time',
    progress: 0.48,
    remainingMin: 39,
    artwork: art.arcanis,
    still: 'tlou-still',
  },
  {
    id: 'r2',
    mediaId: 'm_severance',
    title: 'Severance',
    subtitle: 'S1 Ép. 9 · The We We Are',
    progress: 0.62,
    remainingMin: 16,
    artwork: art.horizon,
    still: 'severance-still',
  },
  {
    id: 'r3',
    mediaId: 'm_andor',
    title: 'Andor',
    subtitle: 'S1 Ép. 7 · Announcement',
    progress: 0.3,
    remainingMin: 33,
    artwork: art.nexus,
    still: 'andor-still',
  },
  {
    id: 'r4',
    mediaId: 'm_foundation',
    title: 'Fondation',
    subtitle: "S1 Ép. 1 · The Emperor's Peace",
    progress: 0.2,
    remainingMin: 56,
    artwork: art.solstice,
    still: 'foundation-still',
  },
]

const browseTitles = [
  ['Interstellar', 2014, 'interstellar', '4K', 'Science-fiction', '2 h 49'],
  ['Inception', 2010, 'inception', '4K', 'Science-fiction', '2 h 28'],
  ['Avatar', 2009, 'avatar', 'HDR', 'Aventure', '2 h 42'],
  ['Matrix', 1999, 'matrix', '4K', 'Action', '2 h 16'],
  ['Mad Max : Fury Road', 2015, 'madmax', 'HDR', 'Action', '2 h 00'],
  ['Avengers : Endgame', 2019, 'endgame', '4K', 'Action', '3 h 01'],
  ['Les Gardiens de la Galaxie', 2014, 'gotg', undefined, 'Aventure', '2 h 01'],
  ['Black Panther', 2018, 'blackpanther', 'HDR', 'Action', '2 h 14'],
  ['Hunger Games', 2012, 'hungergames', undefined, 'Aventure', '2 h 22'],
  ['Spider-Man : No Way Home', 2021, 'nowayhome', '4K', 'Action', '2 h 28'],
  ['Iron Man', 2008, 'ironman', undefined, 'Action', '2 h 06'],
  ['Avengers : Infinity War', 2018, 'infinitywar', '4K', 'Action', '2 h 29'],
] as const

const browsePool = [art.frontier, art.horizon, art.nexus, art.arcanis, art.abysses, art.solstice, art.frontierDune]

export const browseItems = browseTitles.map(([title, year, poster, badge, genre, runtime], i) => ({
  id: `b_${i}`,
  title,
  year,
  genre,
  runtime,
  poster: `poster-${poster}`,
  artwork: { ...browsePool[i % browsePool.length], seed: `browse-${i}` } as ArtworkSpec,
  badge,
}))

/**
 * Home category tiles. Counts are synthetic demo values until the library
 * API answers them. Music and live TV are designed in the web client on
 * demo data; their server side does not exist yet (PRODUCT.md).
 */
export const categories = [
  { id: 'films', to: '/films', label: 'Films', count: '1 284 films', posters: ['poster-interstellar', 'poster-matrix', 'poster-madmax'] },
  { id: 'series', to: '/series', label: 'Séries', count: '212 séries', stills: ['severance-still', 'andor-still', 'tlou-still'] },
  { id: 'tv', to: '/tv', label: 'TV', count: '8 chaînes en direct', channels: true },
  { id: 'music', to: '/musique', label: 'Musique', count: '12 albums', albums: true },
] as const satisfies readonly {
  id: string
  to: string
  label: string
  count: string
  posters?: readonly string[]
  stills?: readonly string[]
  channels?: boolean
  albums?: boolean
}[]

/* ---------------- Viewer account (synthetic) ---------------- */

export type NotificationKind = 'episode' | 'added' | 'library' | 'storage'

export type Notification = {
  id: string
  kind: NotificationKind
  title: string
  body: string
  time: string
  unread: boolean
  /** Still or poster to show, when the notification is about a title. */
  image?: { name: string; kind: 'still' | 'poster' | 'backdrop' }
  to: string
}

export const notifications: Notification[] = [
  {
    id: 'n1',
    kind: 'episode',
    title: 'Nouvel épisode disponible',
    body: 'Severance · S2 Ép. 1 est prêt à être regardé.',
    time: 'Il y a 12 min',
    unread: true,
    image: { name: 'severance-still', kind: 'still' },
    to: '/titre/m_severance',
  },
  {
    id: 'n2',
    kind: 'added',
    title: 'Ajouté en 4K Dolby Vision',
    body: 'Dune : Deuxième partie rejoint la bibliothèque Films.',
    time: 'Il y a 2 h',
    unread: true,
    image: { name: 'dune2-backdrop', kind: 'backdrop' },
    to: '/titre/m_dune2',
  },
  {
    id: 'n3',
    kind: 'library',
    title: 'Scan terminé',
    body: '18 nouveaux titres analysés dans Films. 3 attendent une identification.',
    time: 'Hier, 04:12',
    unread: true,
    to: '/admin/bibliotheques',
  },
  {
    id: 'n4',
    kind: 'storage',
    title: 'Source hors ligne',
    body: 'NAS bureau injoignable depuis 3 h. Les titres restent au catalogue.',
    time: 'Hier, 01:40',
    unread: false,
    to: '/admin/serveur',
  },
  {
    id: 'n5',
    kind: 'episode',
    title: 'Reprise disponible sur ce poste',
    body: 'Andor · S1 Ép. 7, commencé sur la TV du salon.',
    time: 'Lun.',
    unread: false,
    image: { name: 'andor-still', kind: 'still' },
    to: '/titre/m_andor',
  },
]

export type Profile = { id: string; name: string; role: string; kids?: boolean; hue: string }

export const profiles: Profile[] = [
  { id: 'p1', name: 'Camille', role: 'Admin', hue: '#e0645a' },
  { id: 'p2', name: 'Hugo', role: 'Adulte', hue: '#4f7dff' },
  { id: 'p3', name: 'Inès', role: 'Adulte', hue: '#17b8a6' },
  { id: 'p4', name: 'Léo', role: 'Enfant', kids: true, hue: '#f2a93b' },
]

/* ---------------- Administration ---------------- */

export const libraries: Library[] = [
  {
    id: 'lib_films',
    name: 'Films',
    kind: 'movies',
    itemCount: 1284,
    fileCount: 1351,
    sizeBytes: 38.2e12,
    sources: [
      { id: 's1', path: '/mnt/media/films', state: 'online', lastSeen: 'il y a 1 min' },
      { id: 's2', path: '/mnt/nas-salon/films-4k', state: 'online', lastSeen: 'il y a 1 min' },
    ],
    lastScan: 'Aujourd’hui, 04:00',
    pendingMatches: 7,
  },
  {
    id: 'lib_series',
    name: 'Séries',
    kind: 'series',
    itemCount: 212,
    fileCount: 9874,
    sizeBytes: 51.6e12,
    sources: [
      { id: 's3', path: '/mnt/media/series', state: 'online', lastSeen: 'il y a 1 min' },
      { id: 's4', path: '/mnt/nas-bureau/series', state: 'unavailable', lastSeen: 'il y a 3 h' },
    ],
    lastScan: 'En cours',
    scan: { phase: 'analysis', progress: 0.63 },
    pendingMatches: 3,
  },
  {
    id: 'lib_musique',
    name: 'Musique',
    kind: 'music',
    itemCount: 6430,
    fileCount: 71208,
    sizeBytes: 1.9e12,
    sources: [{ id: 's5', path: '/mnt/media/musique', state: 'online', lastSeen: 'il y a 1 min' }],
    lastScan: 'Hier, 04:00',
    pendingMatches: 0,
  },
  {
    id: 'lib_perso',
    name: 'Vidéos de famille',
    kind: 'personal',
    itemCount: 342,
    fileCount: 342,
    sizeBytes: 0.8e12,
    sources: [
      { id: 's6', path: '/srv/famille', state: 'permission_denied', lastSeen: 'il y a 2 j' },
    ],
    lastScan: 'Il y a 2 jours',
    pendingMatches: 0,
  },
]

export const sessions: PlaybackSession[] = [
  {
    id: 'ps_01',
    art: { name: 'mandalorian-backdrop', kind: 'backdrop' },
    user: 'Camille',
    device: 'Salon — LG OLED C3',
    client: 'ProtoFlix TV 0.4',
    title: 'The Mandalorian',
    subtitle: 'S2 Ép. 3',
    state: 'playing',
    mode: 'direct_play',
    reasons: ['Conteneur, vidéo, audio et sous-titres compatibles avec le client'],
    position: 1712,
    duration: 3540,
    video: { source: 'HEVC Main10 · 2160p · Dolby Vision P8.1', output: 'Original' },
    audio: { source: 'E-AC3 Atmos 5.1', output: 'Original' },
    bitrateKbps: 42800,
    network: 'local',
  },
  {
    id: 'ps_02',
    art: { name: 'dune2-backdrop', kind: 'backdrop' },
    user: 'Hugo',
    device: 'Chrome · Windows',
    client: 'ProtoFlix Web 0.4',
    title: 'Dune : Deuxième partie',
    state: 'playing',
    mode: 'remux',
    reasons: ['Conteneur MKV non lisible par le navigateur → HLS fMP4', 'Audio TrueHD non supporté → AAC 5.1'],
    position: 4120,
    duration: 7680,
    video: { source: 'H.264 High · 1080p · SDR', output: 'Copie (sans réencodage)' },
    audio: { source: 'TrueHD 7.1', output: 'AAC 5.1 · 384 kb/s' },
    bitrateKbps: 11200,
    network: 'local',
  },
  {
    id: 'ps_03',
    art: { name: 'severance-still', kind: 'still' },
    user: 'Inès',
    device: 'iPhone 15',
    client: 'ProtoFlix iOS 0.3',
    title: 'Severance',
    subtitle: 'S1 Ép. 9 · The We We Are',
    state: 'playing',
    mode: 'transcode',
    reasons: [
      'Débit limité à 8 Mb/s (accès distant)',
      'Sous-titres PGS → incrustation nécessaire',
      'HDR10 → tone mapping SDR (client non HDR)',
    ],
    position: 980,
    duration: 3120,
    video: { source: 'HEVC Main10 · 2160p · HDR10', output: 'H.264 · 1080p · SDR · 7,2 Mb/s' },
    audio: { source: 'DTS-HD MA 5.1', output: 'AAC stéréo · 192 kb/s' },
    subtitles: { source: 'PGS (fr)', output: 'Incrustés' },
    bitrateKbps: 7400,
    encoder: 'VA-API · Intel UHD 770',
    transcodeSpeed: 2.4,
    network: 'remote',
  },
  {
    id: 'ps_04',
    art: { name: 'arcane-backdrop', kind: 'backdrop' },
    user: 'Léo',
    device: 'Android TV — Shield',
    client: 'ProtoFlix TV 0.4',
    title: 'Arcane',
    subtitle: 'S2 Ép. 1',
    state: 'paused',
    mode: 'direct_play',
    reasons: ['Lecture directe — aucun traitement serveur'],
    position: 2010,
    duration: 2880,
    video: { source: 'HEVC Main10 · 1080p · HDR10', output: 'Original' },
    audio: { source: 'AC3 5.1', output: 'Original' },
    bitrateKbps: 9600,
    network: 'local',
  },
]

export const jobs: Job[] = [
  {
    id: 'j_9812',
    type: 'analysis',
    label: 'Analyse technique — Séries (lot 41/65)',
    state: 'running',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '14:02',
    progress: 0.63,
  },
  {
    id: 'j_9813',
    type: 'metadata',
    label: 'Enrichissement métadonnées — 18 éléments',
    state: 'queued',
    attempts: 0,
    maxAttempts: 5,
    createdAt: '14:03',
  },
  {
    id: 'j_9809',
    type: 'scan',
    label: 'Réconciliation — /mnt/nas-bureau/series',
    state: 'retry_wait',
    attempts: 2,
    maxAttempts: 5,
    createdAt: '13:40',
    error: { code: 'storage_offline', message: 'Source indisponible — aucun fichier marqué supprimé' },
  },
  {
    id: 'j_9790',
    type: 'fingerprint',
    label: 'Empreinte complète — 212 fichiers',
    state: 'succeeded',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '12:15',
    durationMs: 1_284_000,
  },
  {
    id: 'j_9774',
    type: 'analysis',
    label: 'Analyse — Brume (2019).mkv',
    state: 'dead_letter',
    attempts: 3,
    maxAttempts: 3,
    createdAt: '11:02',
    error: { code: 'media_corrupt', message: 'ffprobe : en-tête EBML invalide à l’octet 0x1A45' },
  },
  {
    id: 'j_9768',
    type: 'cleanup',
    label: 'Nettoyage segments temporaires (TTL 6 h)',
    state: 'succeeded',
    attempts: 1,
    maxAttempts: 1,
    createdAt: '10:00',
    durationMs: 4_200,
  },
  {
    id: 'j_9761',
    type: 'artwork',
    label: 'Cache artwork — 96 visuels',
    state: 'failed',
    attempts: 5,
    maxAttempts: 5,
    createdAt: '09:31',
    error: { code: 'provider_rate_limited', message: 'Fournisseur externe : quota atteint (429)' },
  },
]

export const health: ServerHealth = {
  version: '0.1.0-dev',
  build: 'a3f9c21 · 2026-11-04',
  uptime: '6 j 4 h',
  ffmpeg: '7.1.1 (build GPL, sans nonfree)',
  database: 'PostgreSQL 17.6',
  cpu: { model: 'Intel Core i5-13500', cores: 14, load: 0.38 },
  memory: { usedGb: 9.4, totalGb: 32 },
  gpu: { model: 'Intel UHD 770', load: 0.22 },
  accel: [
    {
      id: 'vaapi',
      api: 'VA-API',
      device: 'Intel UHD 770 · /dev/dri/renderD128',
      level: 'validated',
      decode: ['H.264', 'HEVC 10-bit', 'AV1', 'VP9'],
      encode: ['H.264', 'HEVC'],
      note: 'Chaîne décodage → tone mapping → encodage testée sur le corpus de référence',
    },
    {
      id: 'qsv',
      api: 'Intel QSV',
      device: 'Intel UHD 770',
      level: 'experimental',
      decode: ['H.264', 'HEVC 10-bit', 'AV1'],
      encode: ['H.264', 'HEVC', 'AV1'],
      note: 'Encodage AV1 non validé sur tous les profils',
    },
    {
      id: 'sw',
      api: 'Logiciel (libx264 / libx265)',
      device: 'CPU · 14 cœurs',
      level: 'validated',
      decode: ['Tous les codecs du build'],
      encode: ['H.264', 'HEVC'],
      note: 'Fallback utilisé lorsque la chaîne matérielle échoue',
    },
    {
      id: 'nvenc',
      api: 'NVIDIA NVENC',
      device: 'Aucun périphérique',
      level: 'unsupported',
      decode: [],
      encode: [],
    },
  ],
  storage: [
    { label: 'Segments temporaires', usedGb: 14.2, totalGb: 64, quotaGb: 64 },
    { label: 'Artwork & miniatures', usedGb: 22.8, totalGb: 100, quotaGb: 100 },
    { label: 'Base de données', usedGb: 3.1, totalGb: 480 },
  ],
  dependencies: [
    { name: 'PostgreSQL', state: 'ok', detail: 'Latence 1,2 ms · 14 connexions' },
    { name: 'FFmpeg', state: 'ok', detail: '7.1.1 · 1 processus actif' },
    { name: 'Source NAS bureau', state: 'down', detail: 'Hors ligne depuis 3 h — bibliothèque préservée' },
    { name: 'Fournisseur métadonnées', state: 'degraded', detail: 'Quota atteint, reprise à 15:00' },
  ],
}

export const activity: ActivityPoint[] = [
  { t: '08h', direct: 1, remux: 0, transcode: 0 },
  { t: '09h', direct: 1, remux: 1, transcode: 0 },
  { t: '10h', direct: 0, remux: 0, transcode: 0 },
  { t: '11h', direct: 2, remux: 0, transcode: 1 },
  { t: '12h', direct: 3, remux: 1, transcode: 1 },
  { t: '13h', direct: 2, remux: 1, transcode: 0 },
  { t: '14h', direct: 2, remux: 1, transcode: 1 },
]

export const pendingMatches = [
  { id: 'pm1', file: 'Brume.2019.MULTi.1080p.mkv', candidates: 3, best: 'Brume (2019) — 71 %' },
  { id: 'pm2', file: 'Le.Passage.2023.mkv', candidates: 2, best: 'Le Passage (2023) — 64 %' },
  { id: 'pm3', file: 'Echo.S01E03.mkv', candidates: 4, best: 'Écho (2024) — 58 %' },
]

/** The demo libraries' banners: a fan of demo pictures (public/media). */
export const libraryArt: Partial<Record<Library['kind'], { names: string[]; type: 'poster' | 'still' }>> = {
  movies: { names: ['poster-interstellar', 'poster-matrix', 'poster-madmax', 'poster-blackpanther', 'poster-inception', 'poster-avatar'], type: 'poster' },
  series: { names: ['severance-still', 'andor-still', 'tlou-still', 'foundation-still'], type: 'still' },
}
