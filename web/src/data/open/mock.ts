import type * as Demo from '../mock'
import type { ArtworkSpec, Library, MediaSummary, PlaybackSession, ResumeEntry } from '../types'

/*
 * The public demo's catalogue (VITE_DEMO=open, vite.config.ts): what
 * protoflix.club/essayer/ shows instead of data/mock.ts. Only works anyone may
 * show: the Blender Foundation's open movies, under Creative Commons
 * Attribution, credited on every title page (titles.ts) and in the demo
 * banner. Their pictures are frames of the films (public/open, made by
 * scripts/open-demo-media.mjs); what each title page says of its file is what
 * ffprobe read from the file the Blender Foundation publishes.
 * The accounts, sessions, jobs and server figures stay synthetic, as in
 * data/mock.ts: the banner says the whole page is a demonstration.
 */

export { art } from '../../design/scenes'
import { art } from '../../design/scenes'

/* ---------------- Catalogue ---------------- */

export const featured: MediaSummary[] = [
  {
    id: 'm_sintel',
    kind: 'movie',
    title: 'Sintel',
    year: 2010,
    genres: ['Animation', 'Fantasy'],
    extent: '15 min',
    synopsis: 'Une jeune femme traverse un monde hostile à la recherche du bébé dragon qu’elle avait recueilli, et qu’on lui a arraché.',
    badges: ['1080p', '5.1'],
    artwork: art.frontierDune,
    backdrop: 'sintel-backdrop',
    tint: '#b9714a',
    resume: { label: 'Film', remainingMin: 9, progress: 0.4 },
    focusX: 0.5,
  },
  {
    id: 'm_tos',
    kind: 'movie',
    title: 'Tears of Steel',
    year: 2012,
    genres: ['Science-fiction', 'Action'],
    extent: '12 min',
    synopsis: 'Dans un Amsterdam futur, une poignée de scientifiques et de soldats rejoue une rupture amoureuse pour sauver le monde des robots qu’elle a fait naître.',
    badges: ['1080p'],
    artwork: art.nexus,
    backdrop: 'tos-backdrop',
    tint: '#4f7a8c',
    focusX: 0.5,
  },
  {
    id: 'm_bbb',
    kind: 'movie',
    title: 'Big Buck Bunny',
    year: 2008,
    genres: ['Animation', 'Comédie'],
    extent: '10 min',
    synopsis: 'Un lapin géant et paisible se fait tourmenter par trois rongeurs farceurs. Sa patience a des limites : il prépare sa revanche, piège après piège.',
    badges: ['1080p', '5.1'],
    artwork: art.horizon,
    backdrop: 'bbb-backdrop',
    tint: '#6f9a4a',
    focusX: 0.5,
  },
  {
    id: 'm_caminandes',
    kind: 'series',
    title: 'Caminandes',
    year: 2013,
    genres: ['Animation', 'Comédie'],
    extent: '1 saison',
    synopsis: 'En Patagonie, Koro le lama veut toujours ce qui se trouve de l’autre côté de la clôture. Des courts burlesques et muets.',
    badges: ['1080p'],
    artwork: art.solstice,
    backdrop: 'caminandes-backdrop',
    tint: '#c58b4e',
    focusX: 0.5,
  },
  {
    id: 'm_ed',
    kind: 'movie',
    title: 'Elephants Dream',
    year: 2006,
    genres: ['Animation', 'Science-fiction'],
    extent: '11 min',
    synopsis: 'Dans une machine sans fin, le vieux Proog guide le jeune Emo à travers un monde qu’il est seul à voir, jusqu’à ce que leurs deux réalités se heurtent.',
    badges: [],
    artwork: art.abysses,
    backdrop: 'ed-backdrop',
    tint: '#5f8a86',
    focusX: 0.5,
  },
]

export const resume: ResumeEntry[] = [
  {
    id: 'r1',
    mediaId: 'm_sintel',
    title: 'Sintel',
    subtitle: 'Film',
    progress: 0.4,
    remainingMin: 9,
    artwork: art.frontierDune,
    still: 'sintel-still',
  },
  {
    id: 'r2',
    mediaId: 'm_caminandes',
    title: 'Caminandes',
    subtitle: 'S1 Ép. 2 · Gran Dillama',
    progress: 0.3,
    remainingMin: 2,
    artwork: art.solstice,
    still: 'caminandes-still',
    season: 1,
    episode: 2,
  },
]

const browseTitles = [
  ['Sintel', 2010, 'sintel', undefined, 'Animation', '0 h 15'],
  ['Tears of Steel', 2012, 'tos', undefined, 'Science-fiction', '0 h 12'],
  ['Big Buck Bunny', 2008, 'bbb', undefined, 'Animation', '0 h 10'],
  ['Elephants Dream', 2006, 'ed', undefined, 'Science-fiction', '0 h 11'],
] as const

const browsePool = [art.frontierDune, art.nexus, art.horizon, art.abysses]

/** The films, in the order of the catalogue; each has its page (titles.ts). */
const filmIds = ['m_sintel', 'm_tos', 'm_bbb', 'm_ed']

export const browseItems: typeof Demo.browseItems = browseTitles.map(([title, year, poster, badge, genre, runtime], i) => ({
  id: filmIds[i],
  title,
  year,
  genre,
  runtime,
  poster: `poster-${poster}`,
  artwork: { ...browsePool[i % browsePool.length], seed: `browse-${i}` } as ArtworkSpec,
  badge,
})) as unknown as typeof Demo.browseItems

export const categories: readonly (typeof Demo.categories)[number][] = [
  { id: 'films', to: '/films', label: 'Films', count: '4 films', posters: ['poster-sintel', 'poster-tos', 'poster-bbb'] },
  { id: 'series', to: '/series', label: 'Séries', count: '1 série', stills: ['caminandes-still', 'sintel-still', 'tos-still'] },
  { id: 'tv', to: '/tv', label: 'TV', count: '8 chaînes en direct', channels: true },
  { id: 'music', to: '/musique', label: 'Musique', count: '12 albums', albums: true },
] as unknown as readonly (typeof Demo.categories)[number][]

/* ---------------- Viewer account (synthetic) ---------------- */

export const notifications: typeof Demo.notifications = [
  {
    id: 'n1',
    kind: 'added',
    title: 'Ajouté à la bibliothèque',
    body: 'Tears of Steel rejoint la bibliothèque Films.',
    time: 'Il y a 12 min',
    unread: true,
    image: { name: 'tos-backdrop', kind: 'backdrop' },
    to: '/titre/m_tos',
  },
  {
    id: 'n2',
    kind: 'episode',
    title: 'Nouvel épisode disponible',
    body: 'Caminandes · S1 Ép. 2 est prêt à être regardé.',
    time: 'Il y a 2 h',
    unread: true,
    image: { name: 'caminandes-still', kind: 'still' },
    to: '/titre/m_caminandes',
  },
  {
    id: 'n3',
    kind: 'library',
    title: 'Scan terminé',
    body: '5 titres analysés dans Films et Séries. Tous sont identifiés.',
    time: 'Hier, 04:12',
    unread: true,
    to: '/admin/bibliotheques',
  },
  {
    id: 'n4',
    kind: 'storage',
    title: 'Source hors ligne',
    body: 'Disque externe injoignable depuis 3 h. Les titres restent au catalogue.',
    time: 'Hier, 01:40',
    unread: false,
    to: '/admin/serveur',
  },
]

export const profiles: typeof Demo.profiles = [
  { id: 'p1', name: 'Camille', role: 'Admin', hue: '#e0645a' },
  { id: 'p2', name: 'Hugo', role: 'Adulte', hue: '#4f7dff' },
  { id: 'p3', name: 'Inès', role: 'Adulte', hue: '#17b8a6' },
  { id: 'p4', name: 'Léo', role: 'Enfant', kids: true, hue: '#f2a93b' },
]

/* ---------------- Administration (synthetic) ---------------- */

export const libraries: Library[] = [
  {
    id: 'lib_films',
    name: 'Films',
    kind: 'movies',
    itemCount: 4,
    fileCount: 4,
    sizeBytes: 2.82e9,
    sources: [{ id: 's1', path: '/srv/media/films', state: 'online', lastSeen: 'il y a 1 min' }],
    lastScan: 'Aujourd’hui, 04:00',
    pendingMatches: 0,
  },
  {
    id: 'lib_series',
    name: 'Séries',
    kind: 'series',
    itemCount: 1,
    fileCount: 1,
    sizeBytes: 0.13e9,
    sources: [
      { id: 's2', path: '/srv/media/series', state: 'online', lastSeen: 'il y a 1 min' },
      { id: 's3', path: '/mnt/disque-externe/series', state: 'unavailable', lastSeen: 'il y a 3 h' },
    ],
    lastScan: 'En cours',
    scan: { phase: 'analysis', progress: 0.63 },
    pendingMatches: 0,
  },
  {
    id: 'lib_musique',
    name: 'Musique',
    kind: 'music',
    itemCount: 12,
    fileCount: 118,
    sizeBytes: 3.1e9,
    sources: [{ id: 's4', path: '/srv/media/musique', state: 'online', lastSeen: 'il y a 1 min' }],
    lastScan: 'Hier, 04:00',
    pendingMatches: 0,
  },
]

export const sessions: PlaybackSession[] = [
  {
    id: 'ps_01',
    art: { name: 'sintel-backdrop', kind: 'backdrop' },
    user: 'Camille',
    device: 'Salon — Android TV',
    client: 'ProtoFlix TV 1.0',
    title: 'Sintel',
    state: 'playing',
    mode: 'remux',
    reasons: ['Conteneur MKV non lisible par le client → HLS fMP4', 'Vidéo et audio gardés tels quels'],
    position: 412,
    duration: 888,
    video: { source: 'H.264 High · 1080p · SDR', output: 'Copie (sans réencodage)' },
    audio: { source: 'AC-3 5.1', output: 'Original' },
    bitrateKbps: 10600,
    network: 'local',
  },
  {
    id: 'ps_02',
    art: { name: 'tos-backdrop', kind: 'backdrop' },
    user: 'Inès',
    device: 'Téléphone Android',
    client: 'ProtoFlix Android 1.0',
    title: 'Tears of Steel',
    state: 'playing',
    mode: 'transcode',
    reasons: ['Débit limité à 4 Mb/s (accès distant)'],
    position: 268,
    duration: 734,
    video: { source: 'H.264 High · 1080p · SDR', output: 'H.264 · 720p · 3,2 Mb/s' },
    audio: { source: 'MP3 stéréo', output: 'AAC stéréo · 160 kb/s' },
    bitrateKbps: 3400,
    encoder: 'VA-API · Intel UHD (N100)',
    transcodeSpeed: 3.1,
    network: 'remote',
  },
  {
    id: 'ps_03',
    art: { name: 'caminandes-still', kind: 'still' },
    user: 'Léo',
    device: 'Chrome · Windows',
    client: 'ProtoFlix Web 1.0',
    title: 'Caminandes',
    subtitle: 'S1 Ép. 2 · Gran Dillama',
    state: 'paused',
    mode: 'direct_play',
    reasons: ['Lecture directe — aucun traitement serveur'],
    position: 44,
    duration: 146,
    video: { source: 'H.264 High · 1080p · SDR', output: 'Original' },
    audio: { source: 'AAC stéréo', output: 'Original' },
    bitrateKbps: 6900,
    network: 'local',
  },
]

export const jobs: typeof Demo.jobs = [
  {
    id: 'j_9812',
    type: 'analysis',
    label: 'Analyse technique — Séries (lot 1/1)',
    state: 'running',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '14:02',
    progress: 0.63,
  },
  {
    id: 'j_9809',
    type: 'scan',
    label: 'Réconciliation — /mnt/disque-externe/series',
    state: 'retry_wait',
    attempts: 2,
    maxAttempts: 5,
    createdAt: '13:40',
    error: { code: 'storage_offline', message: 'Source indisponible — aucun fichier marqué supprimé' },
  },
  {
    id: 'j_9790',
    type: 'fingerprint',
    label: 'Empreinte complète — 5 fichiers',
    state: 'succeeded',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '12:15',
    durationMs: 41_000,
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
]

export const health: typeof Demo.health = {
  version: '1.0.0',
  build: 'démonstration',
  uptime: '6 j 4 h',
  ffmpeg: '9.0 (build GPL, sans nonfree)',
  database: 'PostgreSQL 17',
  cpu: { model: 'Intel N100', cores: 4, load: 0.21 },
  memory: { usedGb: 3.2, totalGb: 16 },
  gpu: { model: 'Intel UHD (N100)', load: 0.18 },
  accel: [
    {
      id: 'vaapi',
      api: 'VA-API',
      device: 'Intel UHD (N100) · /dev/dri/renderD128',
      level: 'validated',
      decode: ['H.264', 'HEVC 10-bit', 'AV1', 'VP9'],
      encode: ['H.264', 'HEVC'],
      note: 'Chaîne décodage → tone mapping → encodage testée sur le corpus de référence',
    },
    {
      id: 'sw',
      api: 'Logiciel (libx264 / libx265)',
      device: 'CPU · 4 cœurs',
      level: 'validated',
      decode: ['Tous les codecs du build'],
      encode: ['H.264', 'HEVC'],
      note: 'Repli utilisé lorsque la chaîne matérielle échoue',
    },
  ],
  storage: [
    { label: 'Segments temporaires', usedGb: 1.4, totalGb: 32, quotaGb: 32 },
    { label: 'Artwork & miniatures', usedGb: 0.2, totalGb: 20, quotaGb: 20 },
    { label: 'Base de données', usedGb: 0.1, totalGb: 480 },
  ],
  dependencies: [
    { name: 'PostgreSQL', state: 'ok', detail: 'Latence 0,9 ms · 6 connexions' },
    { name: 'FFmpeg', state: 'ok', detail: '9.0 · 1 processus actif' },
    { name: 'Disque externe', state: 'down', detail: 'Hors ligne depuis 3 h — bibliothèque préservée' },
  ],
}

export const activity: typeof Demo.activity = [
  { t: '08h', direct: 1, remux: 0, transcode: 0 },
  { t: '09h', direct: 1, remux: 1, transcode: 0 },
  { t: '10h', direct: 0, remux: 0, transcode: 0 },
  { t: '11h', direct: 2, remux: 0, transcode: 1 },
  { t: '12h', direct: 1, remux: 1, transcode: 1 },
  { t: '13h', direct: 2, remux: 1, transcode: 0 },
  { t: '14h', direct: 1, remux: 1, transcode: 1 },
]

export const pendingMatches: typeof Demo.pendingMatches = []

/** The demo libraries' banners: frames of the films (public/open). */
export const libraryArt: typeof Demo.libraryArt = {
  movies: { names: ['poster-sintel', 'poster-tos', 'poster-bbb', 'poster-ed'], type: 'poster' },
  series: { names: ['caminandes-still', 'sintel-still', 'tos-still'], type: 'still' },
}
