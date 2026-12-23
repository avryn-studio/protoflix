/**
 * Frontend view models.
 *
 * They mirror the concepts of the backend architecture document
 * (MediaItem, MediaVersion, PlaybackSession, Job, LibrarySource…)
 * so swapping mock data for the real REST API is a data-layer change only.
 * Identifiers are opaque strings; raw filesystem paths are never exposed
 * to non-admin views.
 */

export type ArtworkSpec = {
  seed: string
  palette: {
    skyTop: string
    skyMid: string
    horizon: string
    glow: string
    ridges: [string, string, string]
  }
  glowX?: number
  planet?: { x: number; y: number; r: number; light: string; dark: string }
  moon?: { x: number; y: number; r: number }
  skyline?: boolean
  foliage?: boolean
}

export type MediaKind = 'movie' | 'series' | 'episode' | 'music'

/** Technical capabilities proven by analysis — never marketing claims. */
export type TechBadge = '4K UHD' | 'HDR10' | 'HLG' | 'Dolby Vision' | 'Dolby Atmos' | '5.1' | '1080p'

export type MediaSummary = {
  id: string
  kind: MediaKind
  title: string
  year: number
  genres: string[]
  /** e.g. "2 saisons" or "2 h 14 min" */
  extent: string
  synopsis: string
  badges: TechBadge[]
  /** Procedural fallback while the image loads or if it fails. */
  artwork: ArtworkSpec
  /** Textless backdrop and title logo (names in public/media). */
  backdrop?: string
  logo?: string
  /** Horizontal focal point of the backdrop, 0..1 (object-position). */
  focusX?: number
  /** Dominant colour of the backdrop, used to tint the page around it. */
  tint?: string
  /** Where this viewer stopped, when the title is already started. */
  resume?: { label: string; remainingMin: number; progress: number }
}

export type ResumeEntry = {
  id: string
  mediaId: string
  title: string
  subtitle: string
  /** 0..1, durable progress from the server */
  progress: number
  /** Minutes left, as reported by the server. */
  remainingMin: number
  artwork: ArtworkSpec
  /** Episode or film still (name in public/media). */
  still?: string
  /** An episode: where it sits in the series `mediaId`. */
  season?: number
  episode?: number
  /** The episode after the one just finished: not started, no bar. */
  upNext?: boolean
}

/* ---------- Administration ---------- */

export type SourceState = 'online' | 'unavailable' | 'permission_denied' | 'io_error'

export type LibrarySource = {
  id: string
  /** Shown only in admin views. */
  path: string
  state: SourceState
  lastSeen: string
  /** Said on hover: what the server does for this disk. */
  hint?: string
}

export type Library = {
  id: string
  name: string
  kind: 'movies' | 'series' | 'music' | 'books' | 'personal'
  itemCount: number
  fileCount: number
  sizeBytes: number
  sources: LibrarySource[]
  lastScan: string
  scan?: { phase: 'discovery' | 'analysis' | 'metadata'; progress: number }
  pendingMatches: number
}

export type PlaybackMode = 'direct_play' | 'remux' | 'transcode'

export type SessionState =
  | 'negotiating'
  | 'ready'
  | 'playing'
  | 'paused'
  | 'seeking'
  | 'stalled'

export type PlaybackSession = {
  id: string
  /** Artwork of what is playing (name in public/media). */
  art?: { name: string; kind: 'still' | 'backdrop' }
  user: string
  device: string
  client: string
  title: string
  subtitle?: string
  state: SessionState
  mode: PlaybackMode
  /** Human-readable reasons produced by the decision engine. */
  reasons: string[]
  position: number
  duration: number
  video: { source: string; output: string }
  audio: { source: string; output: string }
  subtitles?: { source: string; output: string }
  bitrateKbps: number
  encoder?: string
  /** Several cards at once (ADR 0061): the card doing this conversion now, as people name it. */
  card?: string
  transcodeSpeed?: number
  network: 'local' | 'remote'
}

export type JobState =
  | 'queued'
  | 'running'
  | 'succeeded'
  | 'retry_wait'
  | 'failed'
  | 'cancelled'
  | 'dead_letter'

export type JobType = 'scan' | 'analysis' | 'metadata' | 'fingerprint' | 'cleanup' | 'artwork' | 'probe' | 'tv' | 'download' | 'offline' | 'bench'

export type Job = {
  id: string
  type: JobType
  label: string
  state: JobState
  attempts: number
  maxAttempts: number
  createdAt: string
  durationMs?: number
  progress?: number
  error?: { code: string; message: string }
}

export type SupportLevel = 'validated' | 'experimental' | 'detected' | 'unsupported'

export type AccelBackend = {
  id: string
  api: string
  device: string
  level: SupportLevel
  decode: string[]
  encode: string[]
  note?: string
}

export type ServerHealth = {
  version: string
  build: string
  uptime: string
  ffmpeg: string
  database: string
  cpu: { model: string; cores: number; load: number }
  memory: { usedGb: number; totalGb: number }
  gpu: { model: string; load: number } | null
  accel: AccelBackend[]
  storage: { label: string; usedGb: number; totalGb: number; quotaGb?: number }[]
  dependencies: { name: string; state: 'ok' | 'degraded' | 'down'; detail: string }[]
}

export type ActivityPoint = { t: string; direct: number; remux: number; transcode: number }
