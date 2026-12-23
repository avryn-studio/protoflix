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
import { formatRelative, formatRuntime, formatUptime, t } from '../i18n'
import { perLocale, say } from './localized'

export { art } from '../design/scenes'
import { art } from '../design/scenes'

/*
 * The development demo's data (synthetic), said in the interface's language
 * (data/localized.ts): labels a server's data would get from the
 * dictionaries are built from them here too; the prose is written twice.
 */

const MIN = 60_000
/** A moment so many minutes ago, as a server would date it. */
const ago = (minutes: number) => new Date(Date.now() - minutes * MIN).toISOString()
const genre = {
  scifi: () => say('Science-fiction', 'Science fiction'),
  western: () => 'Western',
  adventure: () => say('Aventure', 'Adventure'),
  thriller: () => 'Thriller',
  drama: () => say('Drame', 'Drama'),
  animation: () => 'Animation',
  action: () => 'Action',
}
const episode = (season: number, n: number, title: string) => t.catalog.library.episode(season, n, title)
const ep = (season: number, n: number) => t.player.overlays.episodeShort(season, n)
/** The French release titles, as a French metadata provider gives them. */
const dune2 = () => say('Dune : Deuxième partie', 'Dune: Part Two')

/* ---------------- Catalogue ---------------- */

export const featured: MediaSummary[] = perLocale(() => [
  {
    id: 'm_mandalorian',
    kind: 'series',
    title: 'The Mandalorian',
    year: 2019,
    genres: [genre.scifi(), genre.western()],
    extent: t.catalog.library.seasons(3),
    synopsis: say(
      "Après la chute de l'Empire, un chasseur de primes solitaire accepte un contrat qui va le lier à un mystérieux enfant que toute la galaxie convoite.",
      'After the fall of the Empire, a lone bounty hunter takes a contract that binds him to a mysterious child the whole galaxy covets.',
    ),
    badges: ['4K UHD', 'HDR10', 'Dolby Vision', 'Dolby Atmos'],
    artwork: art.frontier,
    backdrop: 'mandalorian-backdrop',
    logo: 'mandalorian-logo',
    tint: '#56817a',
    resume: { label: ep(2, 3), remainingMin: 24, progress: 0.38 },
    focusX: 0.6,
  },
  {
    id: 'm_dune2',
    kind: 'movie',
    title: dune2(),
    year: 2024,
    genres: [genre.scifi(), genre.adventure()],
    extent: formatRuntime(166 * MIN),
    synopsis: say(
      'Paul Atréides rejoint les Fremen du désert d’Arrakis et doit choisir entre l’amour et le destin d’un univers qu’il pressent au bord de la guerre sainte.',
      'Paul Atreides joins the Fremen of Arrakis’ desert and must choose between love and the fate of a universe he senses is on the brink of holy war.',
    ),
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
    genres: [genre.scifi(), genre.thriller()],
    extent: formatRuntime(164 * MIN),
    synopsis: say(
      'Trente ans après les événements du premier film, un blade runner exhume un secret enfoui capable de faire basculer ce qui reste de la société.',
      'Thirty years after the events of the first film, a blade runner unearths a buried secret that could topple what is left of society.',
    ),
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
    genres: [genre.scifi(), genre.drama()],
    extent: formatRuntime(169 * MIN),
    synopsis: say(
      'Alors que la Terre se meurt, un ancien pilote franchit un trou de ver avec une poignée d’explorateurs pour trouver un nouveau foyer à l’humanité.',
      'As Earth is dying, a former pilot crosses a wormhole with a handful of explorers to find humanity a new home.',
    ),
    badges: ['4K UHD', 'HDR10', '5.1'],
    artwork: art.abysses,
    backdrop: 'interstellar-backdrop',
    logo: 'interstellar-logo',
    tint: '#c27a8c',
    resume: { label: t.catalog.kinds.movie, remainingMin: 72, progress: 0.57 },
    focusX: 0.7,
  },
  {
    id: 'm_arcane',
    kind: 'series',
    title: 'Arcane',
    year: 2021,
    genres: [genre.animation(), genre.action()],
    extent: t.catalog.library.seasons(2),
    synopsis: say(
      'Entre la cité brillante de Piltover et les bas-fonds de Zaun, deux sœurs que tout oppose se retrouvent au cœur d’une guerre de technologies et de convictions.',
      'Between the shining city of Piltover and the underbelly of Zaun, two sisters at odds in everything end up at the heart of a war of technologies and convictions.',
    ),
    badges: ['4K UHD', 'HDR10', '5.1'],
    artwork: art.arcanis,
    backdrop: 'arcane-backdrop',
    logo: 'arcane-logo',
    tint: '#4475ac',
    focusX: 0.62,
  },
])

export const resume: ResumeEntry[] = perLocale(() => [
  {
    id: 'r1',
    mediaId: 'm_tlou',
    title: 'The Last of Us',
    subtitle: episode(1, 3, 'Long, Long Time'),
    progress: 0.48,
    remainingMin: 39,
    artwork: art.arcanis,
    still: 'tlou-still',
  },
  {
    id: 'r2',
    mediaId: 'm_severance',
    title: 'Severance',
    subtitle: episode(1, 9, 'The We We Are'),
    progress: 0.62,
    remainingMin: 16,
    artwork: art.horizon,
    still: 'severance-still',
  },
  {
    id: 'r3',
    mediaId: 'm_andor',
    title: 'Andor',
    subtitle: episode(1, 7, 'Announcement'),
    progress: 0.3,
    remainingMin: 33,
    artwork: art.nexus,
    still: 'andor-still',
  },
  {
    id: 'r4',
    mediaId: 'm_foundation',
    title: say('Fondation', 'Foundation'),
    subtitle: episode(1, 1, "The Emperor's Peace"),
    progress: 0.2,
    remainingMin: 56,
    artwork: art.solstice,
    still: 'foundation-still',
  },
])

type BrowseRow = [title: string, year: number, poster: string, badge: '4K' | 'HDR' | undefined, genre: string, minutes: number]
const browseTitles = (): BrowseRow[] => [
  ['Interstellar', 2014, 'interstellar', '4K', genre.scifi(), 169],
  ['Inception', 2010, 'inception', '4K', genre.scifi(), 148],
  ['Avatar', 2009, 'avatar', 'HDR', genre.adventure(), 162],
  ['Matrix', 1999, 'matrix', '4K', genre.action(), 136],
  [say('Mad Max : Fury Road', 'Mad Max: Fury Road'), 2015, 'madmax', 'HDR', genre.action(), 120],
  [say('Avengers : Endgame', 'Avengers: Endgame'), 2019, 'endgame', '4K', genre.action(), 181],
  [say('Les Gardiens de la Galaxie', 'Guardians of the Galaxy'), 2014, 'gotg', undefined, genre.adventure(), 121],
  ['Black Panther', 2018, 'blackpanther', 'HDR', genre.action(), 134],
  [say('Hunger Games', 'The Hunger Games'), 2012, 'hungergames', undefined, genre.adventure(), 142],
  [say('Spider-Man : No Way Home', 'Spider-Man: No Way Home'), 2021, 'nowayhome', '4K', genre.action(), 148],
  ['Iron Man', 2008, 'ironman', undefined, genre.action(), 126],
  [say('Avengers : Infinity War', 'Avengers: Infinity War'), 2018, 'infinitywar', '4K', genre.action(), 149],
]

const browsePool = [art.frontier, art.horizon, art.nexus, art.arcanis, art.abysses, art.solstice, art.frontierDune]

export const browseItems = perLocale(() =>
  browseTitles().map(([title, year, poster, badge, genre, minutes], i) => ({
    id: `b_${i}`,
    title,
    year,
    genre,
    runtime: formatRuntime(minutes * MIN),
    poster: `poster-${poster}`,
    artwork: { ...browsePool[i % browsePool.length], seed: `browse-${i}` } as ArtworkSpec,
    badge,
  })),
)

/**
 * Home category tiles. Counts are synthetic demo values until the library
 * API answers them. Music and live TV are designed in the web client on
 * demo data; their server side does not exist yet (PRODUCT.md).
 */
type Category = {
  id: 'films' | 'series' | 'tv' | 'music'
  to: string
  label: string
  count: string
  posters?: readonly string[]
  stills?: readonly string[]
  channels?: boolean
  albums?: boolean
}
export const categories: readonly Category[] = perLocale(() => [
  { id: 'films', to: '/films', label: t.catalog.home.category.films, count: t.catalog.home.films(1284), posters: ['poster-interstellar', 'poster-matrix', 'poster-madmax'] },
  { id: 'series', to: '/series', label: t.catalog.home.category.series, count: t.catalog.home.series(212), stills: ['severance-still', 'andor-still', 'tlou-still'] },
  { id: 'tv', to: '/tv', label: t.catalog.home.category.tv, count: t.catalog.home.channels(8), channels: true },
  { id: 'music', to: '/musique', label: t.catalog.home.category.music, count: t.catalog.music.albums(12), albums: true },
] satisfies Category[])

/* ---------------- Viewer account (synthetic) ---------------- */

export type NotificationKind = 'episode' | 'added' | 'library' | 'storage' | 'request'

export type Notification = {
  id: string
  kind: NotificationKind
  title: string
  body: string
  time: string
  /** Shown under « Today » rather than « Earlier ». */
  today: boolean
  unread: boolean
  /** Still or poster to show, when the notification is about a title. */
  image?: { name: string; kind: 'still' | 'poster' | 'backdrop' }
  to: string
}

export const notifications: Notification[] = perLocale(() => [
  {
    id: 'n1',
    kind: 'episode',
    title: say('Nouvel épisode disponible', 'New episode available'),
    body: say(`Severance · ${ep(2, 1)} est prêt à être regardé.`, `Severance · ${ep(2, 1)} is ready to watch.`),
    time: formatRelative(ago(12)),
    today: true,
    unread: true,
    image: { name: 'severance-still', kind: 'still' },
    to: '/titre/m_severance',
  },
  {
    id: 'n2',
    kind: 'added',
    title: say('Ajouté en 4K Dolby Vision', 'Added in 4K Dolby Vision'),
    body: say(`${dune2()} rejoint la bibliothèque Films.`, `${dune2()} joins the Movies library.`),
    time: formatRelative(ago(120)),
    today: true,
    unread: true,
    image: { name: 'dune2-backdrop', kind: 'backdrop' },
    to: '/titre/m_dune2',
  },
  {
    id: 'n3',
    kind: 'library',
    title: say('Scan terminé', 'Scan finished'),
    body: say('18 nouveaux titres analysés dans Films. 3 attendent une identification.', '18 new titles analyzed in Movies. 3 are waiting to be identified.'),
    time: formatRelative(ago(26 * 60)),
    today: false,
    unread: true,
    to: '/admin/bibliotheques',
  },
  {
    id: 'n4',
    kind: 'storage',
    title: say('Source hors ligne', 'Source offline'),
    body: say('NAS bureau injoignable depuis 3 h. Les titres restent au catalogue.', 'Office NAS unreachable for 3 h. Its titles stay in the catalog.'),
    time: formatRelative(ago(29 * 60)),
    today: false,
    unread: false,
    to: '/admin/serveur',
  },
  {
    id: 'n5',
    kind: 'episode',
    title: say('Reprise disponible sur ce poste', 'Pick up where you left off here'),
    body: say(`Andor · ${ep(1, 7)}, commencé sur la TV du salon.`, `Andor · ${ep(1, 7)}, started on the living room TV.`),
    time: formatRelative(ago(5 * 24 * 60)),
    today: false,
    unread: false,
    image: { name: 'andor-still', kind: 'still' },
    to: '/titre/m_andor',
  },
])

export type Profile = { id: string; name: string; role: string; kids?: boolean; hue: string }

export const profiles: Profile[] = perLocale(() => [
  { id: 'p1', name: 'Camille', role: t.shell.roles.admin, hue: '#e0645a' },
  { id: 'p2', name: 'Hugo', role: t.shell.roles.adult, hue: '#4f7dff' },
  { id: 'p3', name: 'Inès', role: t.shell.roles.adult, hue: '#17b8a6' },
  { id: 'p4', name: 'Léo', role: t.shell.roles.child, kids: true, hue: '#f2a93b' },
])

/* ---------------- Administration ---------------- */

export const libraries: Library[] = perLocale(() => [
  {
    id: 'lib_films',
    name: t.catalog.home.category.films,
    kind: 'movies',
    itemCount: 1284,
    fileCount: 1351,
    sizeBytes: 38.2e12,
    sources: [
      { id: 's1', path: '/mnt/media/films', state: 'online', lastSeen: formatRelative(ago(1)) },
      { id: 's2', path: '/mnt/nas-salon/films-4k', state: 'online', lastSeen: formatRelative(ago(1)) },
    ],
    lastScan: formatRelative(ago(10 * 60)),
    pendingMatches: 7,
  },
  {
    id: 'lib_series',
    name: t.catalog.home.category.series,
    kind: 'series',
    itemCount: 212,
    fileCount: 9874,
    sizeBytes: 51.6e12,
    sources: [
      { id: 's3', path: '/mnt/media/series', state: 'online', lastSeen: formatRelative(ago(1)) },
      { id: 's4', path: '/mnt/nas-bureau/series', state: 'unavailable', lastSeen: formatRelative(ago(180)) },
    ],
    lastScan: formatRelative(ago(26 * 60)),
    scan: { phase: 'analysis', progress: 0.63 },
    pendingMatches: 3,
  },
  {
    id: 'lib_musique',
    name: t.catalog.home.category.music,
    kind: 'music',
    itemCount: 6430,
    fileCount: 71208,
    sizeBytes: 1.9e12,
    sources: [{ id: 's5', path: '/mnt/media/musique', state: 'online', lastSeen: formatRelative(ago(1)) }],
    lastScan: formatRelative(ago(30 * 60)),
    pendingMatches: 0,
  },
  {
    id: 'lib_perso',
    name: say('Vidéos de famille', 'Family videos'),
    kind: 'personal',
    itemCount: 342,
    fileCount: 342,
    sizeBytes: 0.8e12,
    sources: [
      { id: 's6', path: '/srv/famille', state: 'permission_denied', lastSeen: formatRelative(ago(2 * 24 * 60)) },
    ],
    lastScan: formatRelative(ago(2 * 24 * 60)),
    pendingMatches: 0,
  },
])

export const sessions: PlaybackSession[] = perLocale(() => [
  {
    id: 'ps_01',
    art: { name: 'mandalorian-backdrop', kind: 'backdrop' },
    user: 'Camille',
    device: say('Salon — LG OLED C3', 'Living room — LG OLED C3'),
    client: 'ProtoFlix TV 0.4',
    title: 'The Mandalorian',
    subtitle: ep(2, 3),
    state: 'playing',
    mode: 'direct_play',
    reasons: [say('Conteneur, vidéo, audio et sous-titres compatibles avec le client', 'Container, video, audio and subtitles the client can play')],
    position: 1712,
    duration: 3540,
    video: { source: 'HEVC Main10 · 2160p · Dolby Vision P8.1', output: say('Original', 'Original') },
    audio: { source: 'E-AC3 Atmos 5.1', output: say('Original', 'Original') },
    bitrateKbps: 42800,
    network: 'local',
  },
  {
    id: 'ps_02',
    art: { name: 'dune2-backdrop', kind: 'backdrop' },
    user: 'Hugo',
    device: 'Chrome · Windows',
    client: 'ProtoFlix Web 0.4',
    title: dune2(),
    state: 'playing',
    mode: 'remux',
    reasons: [
      say('Conteneur MKV non lisible par le navigateur → HLS fMP4', 'MKV container the browser cannot read → HLS fMP4'),
      say('Audio TrueHD non supporté → AAC 5.1', 'TrueHD audio not supported → AAC 5.1'),
    ],
    position: 4120,
    duration: 7680,
    video: { source: 'H.264 High · 1080p · SDR', output: say('Copie (sans réencodage)', 'Copy (no re-encoding)') },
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
    subtitle: episode(1, 9, 'The We We Are'),
    state: 'playing',
    mode: 'transcode',
    reasons: [
      say('Débit limité à 8 Mb/s (accès distant)', 'Bitrate capped at 8 Mb/s (remote access)'),
      say('Sous-titres PGS → incrustation nécessaire', 'PGS subtitles → burn-in needed'),
      say('HDR10 → tone mapping SDR (client non HDR)', 'HDR10 → SDR tone mapping (client without HDR)'),
    ],
    position: 980,
    duration: 3120,
    video: { source: 'HEVC Main10 · 2160p · HDR10', output: say('H.264 · 1080p · SDR · 7,2 Mb/s', 'H.264 · 1080p · SDR · 7.2 Mb/s') },
    audio: { source: 'DTS-HD MA 5.1', output: 'AAC 2.0 · 192 kb/s' },
    subtitles: { source: 'PGS (fr)', output: say('Incrustés', 'Burned in') },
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
    subtitle: ep(2, 1),
    state: 'paused',
    mode: 'direct_play',
    reasons: [say('Lecture directe — aucun traitement serveur', 'Direct play — no server processing')],
    position: 2010,
    duration: 2880,
    video: { source: 'HEVC Main10 · 1080p · HDR10', output: say('Original', 'Original') },
    audio: { source: 'AC3 5.1', output: say('Original', 'Original') },
    bitrateKbps: 9600,
    network: 'local',
  },
])

export const jobs: Job[] = perLocale(() => [
  {
    id: 'j_9812',
    type: 'analysis',
    label: say('Analyse technique — Séries (lot 41/65)', 'Technical analysis — Series (batch 41/65)'),
    state: 'running',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '14:02',
    progress: 0.63,
  },
  {
    id: 'j_9813',
    type: 'metadata',
    label: say('Enrichissement métadonnées — 18 éléments', 'Metadata enrichment — 18 items'),
    state: 'queued',
    attempts: 0,
    maxAttempts: 5,
    createdAt: '14:03',
  },
  {
    id: 'j_9809',
    type: 'scan',
    label: say('Réconciliation — /mnt/nas-bureau/series', 'Reconciliation — /mnt/nas-bureau/series'),
    state: 'retry_wait',
    attempts: 2,
    maxAttempts: 5,
    createdAt: '13:40',
    error: { code: 'storage_offline', message: say('Source indisponible — aucun fichier marqué supprimé', 'Source unavailable — no file marked deleted') },
  },
  {
    id: 'j_9790',
    type: 'fingerprint',
    label: say('Empreinte complète — 212 fichiers', 'Full fingerprint — 212 files'),
    state: 'succeeded',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '12:15',
    durationMs: 1_284_000,
  },
  {
    id: 'j_9774',
    type: 'analysis',
    label: say('Analyse — Brume (2019).mkv', 'Analysis — Brume (2019).mkv'),
    state: 'dead_letter',
    attempts: 3,
    maxAttempts: 3,
    createdAt: '11:02',
    error: { code: 'media_corrupt', message: say('ffprobe : en-tête EBML invalide à l’octet 0x1A45', 'ffprobe: invalid EBML header at byte 0x1A45') },
  },
  {
    id: 'j_9768',
    type: 'cleanup',
    label: say('Nettoyage segments temporaires (TTL 6 h)', 'Temporary segment clean-up (TTL 6 h)'),
    state: 'succeeded',
    attempts: 1,
    maxAttempts: 1,
    createdAt: '10:00',
    durationMs: 4_200,
  },
  {
    id: 'j_9761',
    type: 'artwork',
    label: say('Cache artwork — 96 visuels', 'Artwork cache — 96 pictures'),
    state: 'failed',
    attempts: 5,
    maxAttempts: 5,
    createdAt: '09:31',
    error: { code: 'provider_rate_limited', message: say('Fournisseur externe : quota atteint (429)', 'External provider: quota reached (429)') },
  },
])

export const health: ServerHealth = perLocale(() => ({
  version: '0.1.0-dev',
  build: 'a3f9c21 · 2026-11-04',
  uptime: formatUptime((6 * 24 + 4) * 60 * MIN),
  ffmpeg: say('7.1.1 (build GPL, sans nonfree)', '7.1.1 (GPL build, no nonfree)'),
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
      note: say('Chaîne décodage → tone mapping → encodage testée sur le corpus de référence', 'Decode → tone mapping → encode chain tested on the reference corpus'),
    },
    {
      id: 'qsv',
      api: 'Intel QSV',
      device: 'Intel UHD 770',
      level: 'experimental',
      decode: ['H.264', 'HEVC 10-bit', 'AV1'],
      encode: ['H.264', 'HEVC', 'AV1'],
      note: say('Encodage AV1 non validé sur tous les profils', 'AV1 encoding not validated on every profile'),
    },
    {
      id: 'sw',
      api: say('Logiciel (libx264 / libx265)', 'Software (libx264 / libx265)'),
      device: say('CPU · 14 cœurs', 'CPU · 14 cores'),
      level: 'validated',
      decode: [say('Tous les codecs du build', 'Every codec in the build')],
      encode: ['H.264', 'HEVC'],
      note: say('Repli utilisé lorsque la chaîne matérielle échoue', 'Fallback used when the hardware chain fails'),
    },
    {
      id: 'nvenc',
      api: 'NVIDIA NVENC',
      device: say('Aucun périphérique', 'No device'),
      level: 'unsupported',
      decode: [],
      encode: [],
    },
  ],
  storage: [
    { label: say('Segments temporaires', 'Temporary segments'), usedGb: 14.2, totalGb: 64, quotaGb: 64 },
    { label: say('Artwork & miniatures', 'Artwork & thumbnails'), usedGb: 22.8, totalGb: 100, quotaGb: 100 },
    { label: say('Base de données', 'Database'), usedGb: 3.1, totalGb: 480 },
  ],
  dependencies: [
    { name: 'PostgreSQL', state: 'ok', detail: say('Latence 1,2 ms · 14 connexions', 'Latency 1.2 ms · 14 connections') },
    { name: 'FFmpeg', state: 'ok', detail: say('7.1.1 · 1 processus actif', '7.1.1 · 1 active process') },
    { name: say('Source NAS bureau', 'Office NAS source'), state: 'down', detail: say('Hors ligne depuis 3 h — bibliothèque préservée', 'Offline for 3 h — library kept') },
    { name: say('Fournisseur métadonnées', 'Metadata provider'), state: 'degraded', detail: say('Quota atteint, reprise à 15:00', 'Quota reached, resumes at 3:00 PM') },
  ],
}))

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
