import type * as Demo from '../mock'
import type { ArtworkSpec, Library, MediaSummary, PlaybackSession, ResumeEntry } from '../types'
import { formatRelative, formatRuntime, formatUptime, t } from '../../i18n'
import { perLocale, say } from '../localized'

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
 * Everything is said in the demo's language (data/localized.ts): the labels a
 * server's data would get from the dictionaries are built from them here too.
 */

const MIN = 60_000
/** A moment so many minutes ago, as a server would date it. */
const ago = (minutes: number) => new Date(Date.now() - minutes * MIN).toISOString()
const genre = {
  animation: () => say('Animation', 'Animation'),
  fantasy: () => say('Fantasy', 'Fantasy'),
  scifi: () => say('Science-fiction', 'Science fiction'),
  action: () => say('Action', 'Action'),
  comedy: () => say('Comédie', 'Comedy'),
}
/** « S1 · Ép. 2 · Gran Dillama », as the server's episodes are labelled (lib/library.ts). */
const caminandesEpisode = () => t.catalog.library.episode(1, 2, 'Gran Dillama')

export { art } from '../../design/scenes'
import { art } from '../../design/scenes'

/* ---------------- Catalogue ---------------- */

export const featured: MediaSummary[] = perLocale(() => [
  {
    id: 'm_sintel',
    kind: 'movie',
    title: 'Sintel',
    year: 2010,
    genres: [genre.animation(), genre.fantasy()],
    extent: formatRuntime(15 * MIN),
    synopsis: say(
      'Une jeune femme traverse un monde hostile à la recherche du bébé dragon qu’elle avait recueilli, et qu’on lui a arraché.',
      'A young woman crosses a hostile world in search of the baby dragon she had taken in, and that was torn from her.',
    ),
    badges: ['1080p', '5.1'],
    artwork: art.frontierDune,
    backdrop: 'sintel-backdrop',
    tint: '#b9714a',
    resume: { label: t.catalog.kinds.movie, remainingMin: 9, progress: 0.4 },
    focusX: 0.5,
  },
  {
    id: 'm_tos',
    kind: 'movie',
    title: 'Tears of Steel',
    year: 2012,
    genres: [genre.scifi(), genre.action()],
    extent: formatRuntime(12 * MIN),
    synopsis: say(
      'Dans un Amsterdam futur, une poignée de scientifiques et de soldats rejoue une rupture amoureuse pour sauver le monde des robots qu’elle a fait naître.',
      'In a future Amsterdam, a handful of scientists and soldiers replay a break-up to save the world from the robots it gave rise to.',
    ),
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
    genres: [genre.animation(), genre.comedy()],
    extent: formatRuntime(10 * MIN),
    synopsis: say(
      'Un lapin géant et paisible se fait tourmenter par trois rongeurs farceurs. Sa patience a des limites : il prépare sa revanche, piège après piège.',
      'A giant, peaceful rabbit is tormented by three prankster rodents. His patience has its limits: he plans his revenge, trap after trap.',
    ),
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
    genres: [genre.animation(), genre.comedy()],
    extent: t.catalog.library.seasons(1),
    synopsis: say(
      'En Patagonie, Koro le lama veut toujours ce qui se trouve de l’autre côté de la clôture. Des courts burlesques et muets.',
      'In Patagonia, Koro the llama always wants what lies on the other side of the fence. Silent slapstick shorts.',
    ),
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
    genres: [genre.animation(), genre.scifi()],
    extent: formatRuntime(11 * MIN),
    synopsis: say(
      'Dans une machine sans fin, le vieux Proog guide le jeune Emo à travers un monde qu’il est seul à voir, jusqu’à ce que leurs deux réalités se heurtent.',
      'Inside an endless machine, old Proog guides young Emo through a world only he can see, until their two realities collide.',
    ),
    badges: [],
    artwork: art.abysses,
    backdrop: 'ed-backdrop',
    tint: '#5f8a86',
    focusX: 0.5,
  },
])

export const resume: ResumeEntry[] = perLocale(() => [
  {
    id: 'r1',
    mediaId: 'm_sintel',
    title: 'Sintel',
    subtitle: t.catalog.kinds.movie,
    progress: 0.4,
    remainingMin: 9,
    artwork: art.frontierDune,
    still: 'sintel-still',
  },
  {
    id: 'r2',
    mediaId: 'm_caminandes',
    title: 'Caminandes',
    subtitle: caminandesEpisode(),
    progress: 0.3,
    remainingMin: 2,
    artwork: art.solstice,
    still: 'caminandes-still',
    season: 1,
    episode: 2,
  },
])

const browseTitles = () =>
  [
    ['Sintel', 2010, 'sintel', undefined, genre.animation(), 15],
    ['Tears of Steel', 2012, 'tos', undefined, genre.scifi(), 12],
    ['Big Buck Bunny', 2008, 'bbb', undefined, genre.animation(), 10],
    ['Elephants Dream', 2006, 'ed', undefined, genre.scifi(), 11],
  ] as const

const browsePool = [art.frontierDune, art.nexus, art.horizon, art.abysses]

/** The films, in the order of the catalogue; each has its page (titles.ts). */
const filmIds = ['m_sintel', 'm_tos', 'm_bbb', 'm_ed']

export const browseItems: typeof Demo.browseItems = perLocale(() =>
  browseTitles().map(([title, year, poster, badge, genre, minutes], i) => ({
  id: filmIds[i],
  title,
  year,
  genre,
  runtime: formatRuntime(minutes * MIN),
  poster: `poster-${poster}`,
  artwork: { ...browsePool[i % browsePool.length], seed: `browse-${i}` } as ArtworkSpec,
  badge,
  })),
) as unknown as typeof Demo.browseItems

export const categories: readonly (typeof Demo.categories)[number][] = perLocale(() => [
  { id: 'films', to: '/films', label: t.catalog.home.category.films, count: t.catalog.home.films(4), posters: ['poster-sintel', 'poster-tos', 'poster-bbb'] },
  { id: 'series', to: '/series', label: t.catalog.home.category.series, count: t.catalog.home.series(1), stills: ['caminandes-still', 'sintel-still', 'tos-still'] },
  { id: 'tv', to: '/tv', label: t.catalog.home.category.tv, count: t.catalog.home.channels(8), channels: true },
  { id: 'music', to: '/musique', label: t.catalog.home.category.music, count: t.catalog.music.albums(12), albums: true },
]) as unknown as readonly (typeof Demo.categories)[number][]

/* ---------------- Viewer account (synthetic) ---------------- */

export const notifications: typeof Demo.notifications = perLocale(() => [
  {
    id: 'n1',
    kind: 'added',
    title: say('Ajouté à la bibliothèque', 'Added to the library'),
    body: say('Tears of Steel rejoint la bibliothèque Films.', 'Tears of Steel joins the Movies library.'),
    time: formatRelative(ago(12)),
    today: true,
    unread: true,
    image: { name: 'tos-backdrop', kind: 'backdrop' },
    to: '/titre/m_tos',
  },
  {
    id: 'n2',
    kind: 'episode',
    title: say('Nouvel épisode disponible', 'New episode available'),
    body: say(`Caminandes · ${caminandesEpisode()} est prêt à être regardé.`, `Caminandes · ${caminandesEpisode()} is ready to watch.`),
    time: formatRelative(ago(120)),
    today: true,
    unread: true,
    image: { name: 'caminandes-still', kind: 'still' },
    to: '/titre/m_caminandes',
  },
  {
    id: 'n3',
    kind: 'library',
    title: say('Scan terminé', 'Scan finished'),
    body: say('5 titres analysés dans Films et Séries. Tous sont identifiés.', '5 titles analyzed in Movies and Series. All of them are identified.'),
    time: formatRelative(ago(26 * 60)),
    today: false,
    unread: true,
    to: '/admin/bibliotheques',
  },
  {
    id: 'n4',
    kind: 'storage',
    title: say('Source hors ligne', 'Source offline'),
    body: say('Disque externe injoignable depuis 3 h. Les titres restent au catalogue.', 'External drive unreachable for 3 h. Its titles stay in the catalog.'),
    time: formatRelative(ago(29 * 60)),
    today: false,
    unread: false,
    to: '/admin/serveur',
  },
])

export const profiles: typeof Demo.profiles = perLocale(() => [
  { id: 'p1', name: 'Camille', role: t.shell.roles.admin, hue: '#e0645a' },
  { id: 'p2', name: 'Hugo', role: t.shell.roles.adult, hue: '#4f7dff' },
  { id: 'p3', name: 'Inès', role: t.shell.roles.adult, hue: '#17b8a6' },
  { id: 'p4', name: 'Léo', role: t.shell.roles.child, kids: true, hue: '#f2a93b' },
])

/* ---------------- Administration (synthetic) ---------------- */

export const libraries: Library[] = perLocale(() => [
  {
    id: 'lib_films',
    name: t.catalog.home.category.films,
    kind: 'movies',
    itemCount: 4,
    fileCount: 4,
    sizeBytes: 2.82e9,
    sources: [{ id: 's1', path: '/srv/media/films', state: 'online', lastSeen: formatRelative(ago(1)) }],
    lastScan: formatRelative(ago(10 * 60)),
    pendingMatches: 0,
  },
  {
    id: 'lib_series',
    name: t.catalog.home.category.series,
    kind: 'series',
    itemCount: 1,
    fileCount: 1,
    sizeBytes: 0.13e9,
    sources: [
      { id: 's2', path: '/srv/media/series', state: 'online', lastSeen: formatRelative(ago(1)) },
      { id: 's3', path: say('/mnt/disque-externe/series', '/mnt/external-drive/series'), state: 'unavailable', lastSeen: formatRelative(ago(180)) },
    ],
    lastScan: formatRelative(ago(26 * 60)),
    scan: { phase: 'analysis', progress: 0.63 },
    pendingMatches: 0,
  },
  {
    id: 'lib_musique',
    name: t.catalog.home.category.music,
    kind: 'music',
    itemCount: 12,
    fileCount: 118,
    sizeBytes: 3.1e9,
    sources: [{ id: 's4', path: say('/srv/media/musique', '/srv/media/music'), state: 'online', lastSeen: formatRelative(ago(1)) }],
    lastScan: formatRelative(ago(30 * 60)),
    pendingMatches: 0,
  },
])

export const sessions: PlaybackSession[] = perLocale(() => [
  {
    id: 'ps_01',
    art: { name: 'sintel-backdrop', kind: 'backdrop' },
    user: 'Camille',
    device: say('Salon — Android TV', 'Living room — Android TV'),
    client: 'ProtoFlix TV 1.0',
    title: 'Sintel',
    state: 'playing',
    mode: 'remux',
    reasons: [
      say('Conteneur MKV non lisible par le client → HLS fMP4', 'MKV container the client cannot read → HLS fMP4'),
      say('Vidéo et audio gardés tels quels', 'Video and audio kept as they are'),
    ],
    position: 412,
    duration: 888,
    video: { source: 'H.264 High · 1080p · SDR', output: say('Copie (sans réencodage)', 'Copy (no re-encoding)') },
    audio: { source: 'AC-3 5.1', output: say('Original', 'Original') },
    bitrateKbps: 10600,
    network: 'local',
  },
  {
    id: 'ps_02',
    art: { name: 'tos-backdrop', kind: 'backdrop' },
    user: 'Inès',
    device: say('Téléphone Android', 'Android phone'),
    client: 'ProtoFlix Android 1.0',
    title: 'Tears of Steel',
    state: 'playing',
    mode: 'transcode',
    reasons: [say('Débit limité à 4 Mb/s (accès distant)', 'Bitrate capped at 4 Mb/s (remote access)')],
    position: 268,
    duration: 734,
    video: { source: 'H.264 High · 1080p · SDR', output: say('H.264 · 720p · 3,2 Mb/s', 'H.264 · 720p · 3.2 Mb/s') },
    audio: { source: 'MP3 2.0', output: 'AAC 2.0 · 160 kb/s' },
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
    subtitle: caminandesEpisode(),
    state: 'paused',
    mode: 'direct_play',
    reasons: [say('Lecture directe — aucun traitement serveur', 'Direct play — no server processing')],
    position: 44,
    duration: 146,
    video: { source: 'H.264 High · 1080p · SDR', output: say('Original', 'Original') },
    audio: { source: 'AAC 2.0', output: say('Original', 'Original') },
    bitrateKbps: 6900,
    network: 'local',
  },
])

export const jobs: typeof Demo.jobs = perLocale(() => [
  {
    id: 'j_9812',
    type: 'analysis',
    label: say('Analyse technique — Séries (lot 1/1)', 'Technical analysis — Series (batch 1/1)'),
    state: 'running',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '14:02',
    progress: 0.63,
  },
  {
    id: 'j_9809',
    type: 'scan',
    label: say('Réconciliation — /mnt/disque-externe/series', 'Reconciliation — /mnt/external-drive/series'),
    state: 'retry_wait',
    attempts: 2,
    maxAttempts: 5,
    createdAt: '13:40',
    error: { code: 'storage_offline', message: say('Source indisponible — aucun fichier marqué supprimé', 'Source unavailable — no file marked deleted') },
  },
  {
    id: 'j_9790',
    type: 'fingerprint',
    label: say('Empreinte complète — 5 fichiers', 'Full fingerprint — 5 files'),
    state: 'succeeded',
    attempts: 1,
    maxAttempts: 3,
    createdAt: '12:15',
    durationMs: 41_000,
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
])

export const health: typeof Demo.health = perLocale(() => ({
  version: '1.0.0',
  build: say('démonstration', 'demonstration'),
  uptime: formatUptime((6 * 24 + 4) * 60 * MIN),
  ffmpeg: say('9.0 (build GPL, sans nonfree)', '9.0 (GPL build, no nonfree)'),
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
      note: say('Chaîne décodage → tone mapping → encodage testée sur le corpus de référence', 'Decode → tone mapping → encode chain tested on the reference corpus'),
    },
    {
      id: 'sw',
      api: say('Logiciel (libx264 / libx265)', 'Software (libx264 / libx265)'),
      device: say('CPU · 4 cœurs', 'CPU · 4 cores'),
      level: 'validated',
      decode: [say('Tous les codecs du build', 'Every codec in the build')],
      encode: ['H.264', 'HEVC'],
      note: say('Repli utilisé lorsque la chaîne matérielle échoue', 'Fallback used when the hardware chain fails'),
    },
  ],
  storage: [
    { label: say('Segments temporaires', 'Temporary segments'), usedGb: 1.4, totalGb: 32, quotaGb: 32 },
    { label: say('Artwork & miniatures', 'Artwork & thumbnails'), usedGb: 0.2, totalGb: 20, quotaGb: 20 },
    { label: say('Base de données', 'Database'), usedGb: 0.1, totalGb: 480 },
  ],
  dependencies: [
    { name: 'PostgreSQL', state: 'ok', detail: say('Latence 0,9 ms · 6 connexions', 'Latency 0.9 ms · 6 connections') },
    { name: 'FFmpeg', state: 'ok', detail: say('9.0 · 1 processus actif', '9.0 · 1 active process') },
    { name: say('Disque externe', 'External drive'), state: 'down', detail: say('Hors ligne depuis 3 h — bibliothèque préservée', 'Offline for 3 h — library kept') },
  ],
}))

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
