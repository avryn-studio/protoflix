/*
 * The public demo's server (VITE_DEMO=open, protoflix.club/essayer/): there is
 * none, so nothing may leave for one. On that site /api/ belongs to the site's
 * own accounts service; a request from the demo must never reach it.
 *
 * Installed before anything else (main.tsx), this module answers every
 * same-origin /api/ request in the page itself:
 * - a playback session gets a real answer: a short excerpt of the film,
 *   converted ahead by the server's FFmpeg into the HLS fMP4 a server sends
 *   (site/, docs/operations/site.md), so the real player plays real video;
 * - everything else gets what the development demo gets when no server runs
 *   (502): the pages draw their demo data, as they do there.
 * No EventSource either: the store reads the catalogue without its stream.
 */
import type { ApiVersion } from './library'
import type { ApiSession } from '../features/player/serverPlayback'

const OPEN = import.meta.env.VITE_DEMO_OPEN === 'true'
const base = import.meta.env.BASE_URL

type Clip = {
  /** Folder under /essayer/medias/. */
  dir: string
  /** Length of the excerpt, ms. */
  ms: number
  /** Where the excerpt starts in the film, s: said in the player's information panel. */
  from: number
  source: { video: string; width: number; height: number; audio: string; channels: number }
  subtitles?: { id: string; language: string; label: string }[]
}

/** The excerpts, by demo title (an episode: the series, with its season and episode). */
export const CLIPS: Record<string, Clip> = {
  m_sintel: {
    dir: 'sintel',
    ms: 60_000,
    from: 100,
    source: { video: 'h264', width: 1920, height: 818, audio: 'ac3', channels: 6 },
    subtitles: [
      // i18n-ignore: what a server would send (demo data, lib/openDemo.ts)
      { id: 'st-fr', language: 'fr', label: 'Français' },
      // i18n-ignore: what a server would send (demo data, lib/openDemo.ts)
      { id: 'st-en', language: 'en', label: 'Anglais' },
    ],
  },
  m_tos: { dir: 'tears-of-steel', ms: 60_000, from: 75, source: { video: 'h264', width: 1920, height: 800, audio: 'mp3', channels: 2 } },
  m_bbb: { dir: 'big-buck-bunny', ms: 60_000, from: 165, source: { video: 'h264', width: 1920, height: 1080, audio: 'aac', channels: 6 } },
  m_ed: { dir: 'elephants-dream', ms: 60_000, from: 60, source: { video: 'h264', width: 1024, height: 576, audio: 'aac', channels: 2 } },
  m_caminandes: { dir: 'caminandes-gran-dillama', ms: 146_000, from: 0, source: { video: 'h264', width: 1920, height: 1080, audio: 'aac', channels: 2 } },
}

/** The version the player reads its tracks from, as the server would describe the file. */
export function openVersion(id: string): ApiVersion | undefined {
  const c = CLIPS[id]
  if (!c) return undefined
  return {
    id: `v-${id}`,
    // i18n-ignore: what a server would send (demo data, lib/openDemo.ts)
    label: 'Extrait',
    technical: { duration_ms: c.ms },
    video: [{ id: 'v0', kind: 'video', codec: c.source.video, width: c.source.width, height: c.source.height, bit_depth: 8 }],
    audio: [{ id: 'a0', kind: 'audio', language: 'en', codec: c.source.audio, channels: c.source.channels, default: true }],
    subtitles: (c.subtitles ?? []).map((s) => ({ id: s.id, kind: 'subtitle', language: s.language, label: s.label, subtitle_format: 'text', external: true })),
    chapters: [],
    previews: null,
    markers: [],
  }
}

function session(itemId: string, id: string, positionMs = 0): ApiSession | null {
  const c = CLIPS[itemId]
  if (!c) return null
  return {
    id,
    state: 'ready',
    // Converted ahead: the picture and the sound of the published file, re-encoded once
    // into H.264 and AAC stereo, as a server does for a browser that cannot read the original.
    mode: 'transcode',
    delivery: {
      protocol: 'hls_fmp4',
      // i18n-ignore: what a server would send (demo data, lib/openDemo.ts)
      url: `${base}medias/${c.dir}/index.m3u8`,
      subtitles: (c.subtitles ?? []).map((s) => ({ track_id: s.id, url: `${base}medias/${c.dir}/${s.language}.vtt`, external: true, language: s.language, title: s.label })),
    },
    duration_ms: c.ms,
    selected: { version_id: `v-${itemId}`, audio_track_id: 'a0', subtitle_delivery: c.subtitles ? 'sidecar_webvtt' : 'none' },
    output: { video_codec: 'h264', width: c.source.width, height: c.source.height, audio_codec: 'aac', channels: 2, bitrate_bps: 4_500_000 },
    // as the server says it (playback/decide.go): an AAC 5.1 track is a matter of channels, AC-3 or MP3 one of codec
    reasons:
      c.source.audio !== 'aac'
        ? [{ code: 'audio_codec_unsupported', track: 'audio', params: { codec: c.source.audio } }]
        : c.source.channels > 2
          ? [{ code: 'audio_channels_unsupported', track: 'audio', params: { channels: c.source.channels, max_channels: 2 } }]
          : [],
    position_ms: positionMs,
    timeline_offset_ms: 0,
    output_complete: true,
    support: 'validated',
  }
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

async function answer(url: URL, method: string, body: BodyInit | null | undefined): Promise<Response> {
  const p = url.pathname
  const read = async () => {
    try {
      return typeof body === 'string' ? JSON.parse(body) : {}
    } catch {
      return {}
    }
  }
  if (p === '/api/v1/playback/sessions' && method === 'POST') {
    const b = await read()
    const s = session(b.item_id, `demo-${b.item_id}-${Date.now()}`, b.start_position_ms ?? 0)
    // i18n-ignore: what a server would send (demo data, lib/openDemo.ts)
    return s ? json(s, 201) : json({ code: 'demo', title: 'Pas d’extrait pour ce titre dans la démonstration.' }, 404)
  }
  if (p === '/api/v1/playback/plan-preview') {
    const b = await read()
    const s = session(b.item_id, 'preview')
    return s ? json({ ...s, playable_now: true }) : new Response(null, { status: 502 })
  }
  const m = p.match(/^\/api\/v1\/playback\/sessions\/(demo-(.+)-\d+)(\/progress)?$/)
  if (m) {
    if (method === 'DELETE') return new Response(null, { status: 204 })
    if (m[3]) return json({})
    const b = method === 'PATCH' ? await read() : {}
    return json(session(m[2], m[1], b.position_ms ?? 0))
  }
  // The link measure (capabilities.ts): the bytes asked for, so « Auto » finds a fast link.
  if (p === '/api/v1/playback/bandwidth-test') {
    const n = Math.min(Number(url.searchParams.get('bytes')) || 0, 4_000_000)
    return new Response(new Uint8Array(n), { status: 200, headers: { 'Content-Type': 'application/octet-stream' } })
  }
  // i18n-ignore: what a server would send (demo data, lib/openDemo.ts)
  return new Response(null, { status: 502, statusText: 'Démonstration sans serveur' })
}

if (OPEN && typeof window !== 'undefined') {
  const real = window.fetch.bind(window)
  window.fetch = (input: RequestInfo | URL, init?: RequestInit) => {
    const href = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const url = new URL(href, location.href)
    if (url.origin !== location.origin || !url.pathname.startsWith('/api/')) return real(input, init)
    const method = (init?.method ?? (input instanceof Request ? input.method : 'GET')).toUpperCase()
    return answer(url, method, init?.body)
  }
  // No stream to subscribe to: the store reads without one (api/store.ts).
  ;(window as { EventSource?: unknown }).EventSource = undefined
  // A beacon (the last position, on leaving) would leave for the site's accounts service.
  if (navigator.sendBeacon) navigator.sendBeacon = () => true
  // Uploads go through XMLHttpRequest (progress): towards /api/ they fail at once, as without a server.
  const open = XMLHttpRequest.prototype.open as (this: XMLHttpRequest, ...a: unknown[]) => void
  XMLHttpRequest.prototype.open = function (this: XMLHttpRequest, method: string, href: string | URL, ...rest: unknown[]) {
    const url = new URL(String(href), location.href)
    const blocked = url.origin === location.origin && url.pathname.startsWith('/api/')
    // i18n-ignore: what a server would send (demo data, lib/openDemo.ts)
    return open.call(this, method, blocked ? 'about:blank' : href, ...rest)
  } as typeof XMLHttpRequest.prototype.open
}
