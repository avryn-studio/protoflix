import type Hls from 'hls.js/light'
import { autoCapabilities, capabilitiesFor, forgetHevc, measuredBandwidth, sendsHevc } from './capabilities'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError, csrfToken } from '../../lib/api'
import type { ApiTrack } from '../../lib/library'
import { codec, refreshCatalogue } from '../../lib/library'
import { askSession, fewTimes, STOPPED } from '../../lib/playbackSession'
import { continueResource, historyResource } from '../../api/resources/me'
import { invalidate } from '../../api/store'
import type { Plan } from './playback'
import { describeError, planReason } from '../../api/errors'
import { formatNumber, t as dict } from '../../i18n'
import { bufferAhead, START_WAIT_MS, startBufferMs, Throughput } from './adaptive'
import type { Advice } from './adaptive'
import { carriedLimit, carryLimit, takePrepared } from './nextUp'
import { dropPrefetched, memoryLoaders } from './prefetch'

/*
 * Playback of a real file through a server session (POST /api/v1/playback/
 * sessions): the server decides direct play, remux or transcode; this hook
 * feeds the <video>, keeps the film's timeline (timeline_offset_ms for HLS),
 * seeks inside what is produced or asks the server to restart further on,
 * sends progress every 10 s and loads WebVTT subtitles on the player clock.
 */

type Delivery = {
  protocol: 'http_range' | 'hls_fmp4'
  url: string
  subtitles?: { track_id: string; url: string; external?: boolean; language?: string; title?: string; forced?: boolean }[]
}

export type ApiSession = {
  id: string
  state: string
  mode: 'direct_play' | 'remux' | 'transcode'
  delivery: Delivery
  duration_ms?: number
  selected?: { version_id: string; audio_track_id?: string; subtitle_track_id?: string | null; subtitle_delivery?: 'none' | 'sidecar_webvtt' | 'in_stream' | 'burn_in' }
  output?: { video_codec?: string; width?: number; height?: number; hdr?: string | null; audio_codec?: string; channels?: number; bitrate_bps?: number }
  reasons: { code: string; track: string; params?: Record<string, unknown> }[]
  position_ms?: number
  timeline_offset_ms?: number
  output_complete?: boolean
  conversion_speed?: number
  renew_after_ms?: number
  support?: 'validated' | 'experimental'
  /** The hardware chain failed at start: the processor took over. */
  software_fallback?: boolean
  /** What converts the picture now; absent when it is kept. */
  video_encoder?: 'hardware' | 'software'
}

export type ServerQuality = 'auto' | 'original' | '1080p' | '720p' | '480p'

const serverQualityIds: readonly ServerQuality[] = ['auto', 'original', '1080p', '720p', '480p']

/** The qualities a server offers, labelled in the interface's language. */
export const serverQualities = (): readonly { id: ServerQuality; label: string; detail: string }[] =>
  serverQualityIds.map((id) => ({ id, ...dict.player.serverQualities[id] }))


/** The browser family, for the server's client profiles. */
export function profile() {
  const ua = navigator.userAgent
  if (/Firefox\//.test(ua)) return 'web-firefox@1'
  if (/Safari\//.test(ua) && !/Chrome|Chromium|Edg\//.test(ua)) return 'web-safari@1'
  return 'web-chromium@1'
}


/** The session as the player's info panel draws it. */
export function planOf(s: ApiSession, video?: ApiTrack, audio?: ApiTrack): Plan & { mode: ApiSession['mode'] } {
  const o = s.output ?? {}
  const tp = dict.player.plan
  const vKept = s.mode !== 'transcode' || (!!o.video_codec && video?.codec === o.video_codec && !s.reasons.some((r) => r.track === 'video'))
  const aKept = !s.reasons.some((r) => r.track === 'audio' && r.code !== 'audio_track_selection')
  const vSrc = video ? [video.height ? `${video.height}p` : '', codec(video.codec), video.profile].filter(Boolean).join(' · ') : tp.video
  const aSrc = audio ? [codec(audio.codec), audio.channel_layout?.replace('(side)', '')].filter(Boolean).join(' ') : tp.audio
  return {
    mode: s.mode,
    label: tp.modes[s.mode],
    video: { source: vSrc, output: vKept ? tp.copy : [o.height ? `${o.height}p` : '', codec(o.video_codec)].filter(Boolean).join(' · '), kept: vKept },
    audio: { source: aSrc, output: aKept ? tp.copy : [codec(o.audio_codec), o.channels ? tp.channels(o.channels) : ''].filter(Boolean).join(' · '), kept: aKept },
    reasons: [...(s.reasons.length ? s.reasons.map((r) => planReason(r, 'self')) : [tp.directReason]), ...(s.software_fallback ? [tp.softwareFallback] : [])],
    // A target for conversions only: the real outgoing rate is not measured.
    bitrate: o.bitrate_bps && s.mode === 'transcode' ? tp.target(`${formatNumber(o.bitrate_bps / 1e6, 1)} ${dict.units.bitrate.mbps}`) : tp.fileBitrate,
    encoder: s.mode === 'transcode' && !vKept && s.video_encoder ? tp[s.video_encoder] : undefined,
  }
}

/** The server's forecast for this browser (POST /playback/plan-preview), without starting anything. */
export function usePlanPreview(itemId?: string, versionId?: string) {
  const [preview, setPreview] = useState<(ApiSession & { playable_now?: boolean }) | null>(null)
  useEffect(() => {
    if (!itemId) return
    const run = { live: true }
    // The same capabilities as a playback would send (HEVC when proven), so the forecast says what will happen.
    capabilitiesFor('original', profile())
      .then((capabilities) =>
        api<Omit<ApiSession, 'id' | 'state' | 'delivery'> & { playable_now?: boolean }>('/api/v1/playback/plan-preview', {
          method: 'POST',
          body: { item_id: itemId, version_id: versionId, capabilities },
        }),
      )
      .then((p) => run.live && setPreview({ ...p, id: '', state: 'preview', delivery: { protocol: 'http_range', url: '' } }))
      .catch(() => run.live && setPreview(null))
    return () => {
      run.live = false
    }
  }, [itemId, versionId])
  return preview
}

/* ---------- WebVTT ---------- */

/** `band`: a translation drawn on a black band over the line it stands for (ADR 0069). In % of the film's picture. */
export type Cue = { start: number; end: number; text: string; band?: Band }
export type Band = { bottom: number; center: number; width: number; height: number }

/** Where a band goes, from the cue's own settings and its class `bandNNN` (its height, in thousandths). */
function bandOf(settings: string, text: string): Band | undefined {
  const height = text.match(/^<c[^>]*\.band(\d{3})\b/)?.[1]
  const bottom = settings.match(/\bline:([\d.]+)%/)?.[1]
  if (!height || !bottom) return undefined
  return {
    bottom: 100 - Number(bottom),
    center: Number(settings.match(/\bposition:([\d.]+)%/)?.[1] ?? 50),
    width: Number(settings.match(/\bsize:([\d.]+)%/)?.[1] ?? 60),
    height: Number(height) / 10,
  }
}

function parseTime(t: string) {
  const p = t.trim().split(':').map(Number)
  return p.length === 3 ? p[0] * 3600 + p[1] * 60 + p[2] : p[0] * 60 + p[1]
}

/** WebVTT escapes these in cue text (the server's converted SRT does); &amp; is decoded last. */
const ENTITIES: Record<string, string> = { lt: '<', gt: '>', nbsp: ' ', lrm: '‎', rlm: '‏' }

/** A band comes a little before the line it hides and leaves a little after (s): the line is never seen. */
const BAND_MORE = 0.08

/** Seconds until a band comes or goes, to draw it then and not at the next `timeupdate`. */
export function bandWait(cues: Cue[], now: number): number | undefined {
  const c = cues.find((x) => x.band && x.end > now)
  return c && (c.start > now ? c.start : c.end) - now
}

export function parseVtt(body: string): Cue[] {
  const out: Cue[] = []
  for (const block of body.replace(/\r/g, '').split(/\n\n+/)) {
    const lines = block.split('\n')
    const i = lines.findIndex((l) => l.includes('-->'))
    if (i < 0) continue
    const [a, b] = lines[i].split('-->')
    const raw = lines.slice(i + 1).join('\n')
    const text = raw
      .replace(/<[^>]+>/g, '')
      .replace(/&(lt|gt|nbsp|lrm|rlm);/g, (_, e: string) => ENTITIES[e])
      .replace(/&amp;/g, '&')
      .trim()
    if (!text) continue
    const band = bandOf(b, raw)
    const more = band ? BAND_MORE : 0
    out.push({ start: Math.max(parseTime(a) - more, 0), end: parseTime(b.trim().split(/\s+/)[0]) + more, text, ...(band && { band }) })
  }
  return out
}

/* ---------- The hook ---------- */

export type Engine = {
  video: React.RefObject<HTMLVideoElement | null>
  session: ApiSession | null
  /** How many times the server said the player waits for it (its processor does not keep up). */
  serverBehind: number
  /** The height « Jamais de pause » lowered the picture to; 0 while it is the planned one. */
  lowered: number
  /** Position in the film, seconds. */
  position: number
  /** The same, read from the <video> at this instant (position follows timeupdate, a few times a second). */
  positionNow: () => number
  /** Where the film is, or where it is going: what a jump of ten seconds counts from. */
  heading: () => number
  playing: boolean
  /** The stream came to its end, which may be a little before the length the server gives (a longer track in the file). */
  ended: boolean
  /**
   * Played or paused from outside the page (a headset's or keyboard's media key, the system's
   * controls, picture in picture): the wish the player should now hold. `n` counts them.
   */
  outside: { n: number; play: boolean }
  /** Waiting for data (start, seek, slow conversion). */
  waiting: boolean
  /** End of what the browser holds around the position, in film seconds (the real buffer). */
  buffered: number
  /** A jump beyond what is produced, while the server restarts there: its target, in seconds. */
  seekingTo: number | null
  error: { text: string; retry: boolean } | null
  cues: Cue[]
  play: () => void
  pause: () => void
  seek: (seconds: number) => void
  /** New decision: another audio track or quality. */
  restart: (o: { audio?: string; quality?: ServerQuality }) => void
  retry: () => void
  /** A text track (WebVTT on the player clock), or none. */
  setSubtitle: (trackId: string | null) => void
  /**
   * An image track (PGS, VobSub) burnt into the picture, or none: a new
   * session at the current position. The playback in progress goes on
   * until the new one is accepted, and stays if the server refuses.
   */
  burnSubtitle: (trackId: string | null) => Promise<BurnOutcome>
  /** The image track burnt into this session, if any. */
  burnt: string | null
  /** The last change the automatic quality made, and the height it gave (none: the file as it is). */
  adapted: { advice: Advice; height?: number; k: number } | null
}

export type BurnOutcome = { ok: true } | { ok: false; text: string }

type Options = {
  itemId: string
  versionId?: string
  start: number
  audio?: string
  quality: ServerQuality
  /** A text track to show from the start (image tracks are burnt in only when chosen in the player). */
  subtitle: string | null
  /** An image track chosen in the player for an earlier episode: burnt in from the start (chain.ts). */
  burn?: string
}

const now = () => new Date().toISOString()

/** Why a stream stopped: cut off, refused by the browser, or ended before its film. */
type Loss = 'cut' | 'refused' | 'short'

/** Close enough to the film's end to call it ended, as the apps do (EndVerdict.kt). */
const END_SLACK_S = 5

/**
 * What the end of a stream means: the film's end, or a stream that stopped early. A file sent as
 * it is ends where it ends, unless far before the film's end. A conversion's list also ends when its
 * encoder stops (disk budget, crash): far from the film's end, the server is asked whether all was made.
 */
export function endVerdict(s: Pick<ApiSession, 'mode' | 'duration_ms'>, position: number): 'ended' | 'ask' | 'unreadable' {
  const length = (s.duration_ms ?? 0) / 1000
  if (s.mode === 'direct_play') return length > 0 && position < length - 60 && position < length * 0.9 ? 'unreadable' : 'ended'
  return length <= 0 || position >= length - END_SLACK_S ? 'ended' : 'ask'
}

/** The last position, then the end of a session (its conversion stops). */
function closeSession(id: string, positionMs: number, seq: number) {
  void api(`/api/v1/playback/sessions/${id}/progress`, {
    method: 'PUT',
    body: { position_ms: positionMs, state: 'paused', seq, client_event_at: now() },
  })
    .catch(() => {})
    .finally(() => {
      // Once the last position is saved: "Reprendre" and the history change.
      invalidate(continueResource)
      invalidate(historyResource)
      void api(`/api/v1/playback/sessions/${id}`, { method: 'DELETE' }).catch(() => {})
    })
}

export function useServerPlayback(o: Options): Engine {
  const video = useRef<HTMLVideoElement | null>(null)
  const hls = useRef<Hls | null>(null)
  const [session, setSessionState] = useState<ApiSession | null>(null)
  // The session as of now, for handlers that may have been made before it arrived (a seek
  // from controls drawn earlier would otherwise see none and be dropped without a word).
  const current = useRef<ApiSession | null>(null)
  const setSession = useCallback((s: ApiSession | null) => {
    current.current = s
    setSessionState(s)
  }, [])
  const [position, setPosition] = useState(o.start)
  const [playing, setPlaying] = useState(false)
  const [ended, setEnded] = useState(false)
  const [outside, setOutside] = useState({ n: 0, play: true })
  const [waiting, setWaiting] = useState(true)
  const [buffered, setBuffered] = useState(o.start)
  const [seekingTo, setSeekingTo] = useState<number | null>(null)
  const [error, setError] = useState<Engine['error']>(null)
  const [cues, setCues] = useState<Cue[]>([])
  const [subtitle, setSubtitle] = useState(o.subtitle)
  const [choice, setChoice] = useState({ audio: o.audio, quality: o.quality, start: o.start, k: 0 })
  // The image track every new session asks for (a change of audio or quality keeps it).
  const burn = useRef<string | null>(o.burn ?? null)
  // Automatic quality (ADR 0026): the limit the server advised, kept by every new session in « auto »
  // (null: none yet, the link is measured at the start); the segments' speed; the last change.
  // An episode that follows another starts under the limit the previous one learned (nextUp.ts).
  const limit = useRef<number | null>(carriedLimit())
  const speed = useRef(new Throughput())
  const [adapted, setAdapted] = useState<Engine['adapted']>(null)
  const [serverBehind, setServerBehind] = useState(0)
  const [lowered, setLowered] = useState(0)
  const adapting = useRef(false)
  // The heartbeat is made before the switch it may call for: it reaches it through here.
  const onAdvice = useRef<(a: Advice) => void>(() => {})
  // So does a stream that breaks off, told by handlers made before `lost`.
  const onLost = useRef<(why: Loss) => void>(() => {})
  const asking = useRef('')
  const again = useRef(fewTimes())
  // The jump the server is restarting its conversion for, and where the viewer went meanwhile.
  const jump = useRef<{ busy: boolean; next: number | null }>({ busy: false, next: null })
  // Mutable state read by event handlers and timers.
  const live = useRef({ offset: 0, seq: 0, sessionId: '', protocol: '' as Delivery['protocol'] | '', position: o.start, wantPlay: true, hevc: false, played: false, stalled: false, holding: false, stream: 0, broken: false, going: false })

  const offsetOf = (s: ApiSession) => (s.delivery.protocol === 'hls_fmp4' ? (s.timeline_offset_ms ?? 0) / 1000 : 0)

  // The session handed over by nextUp.ts: its first attach reads what was downloaded ahead for it
  // (prefetch.ts); the next one lets go of it.
  const preparedId = useRef<string | null>(null)
  const prefetchedFor = useRef<string | null>(null)

  /**
   * Feeds a delivery to the <video>: the file itself, or an HLS playlist. A stream that starts
   * from nothing on a tight link holds its start until a few seconds are buffered (startBufferMs);
   * one read ahead (nextUp.ts), or a new token for the same stream, plays at once.
   */
  const attach = useCallback(async (s: ApiSession, at: number, renew = false) => {
    // Any other stream (a seek further on, a new token, another track or quality) lets go of it:
    // a restart rewrites the same segment names, what is held would no longer be its picture.
    // Only what was held for this player: during the countdown, the next episode's is held too.
    const ahead = preparedId.current === s.id
    preparedId.current = null
    if (!ahead && prefetchedFor.current) {
      dropPrefetched(prefetchedFor.current)
      prefetchedFor.current = null
    }
    const v = video.current
    if (!v) return
    const L = live.current
    const stream = ++L.stream
    L.holding = false
    L.offset = offsetOf(s)
    L.protocol = s.delivery.protocol
    // A new stream: a wait before it plays is its start, not a stall.
    L.played = false
    L.stalled = false
    // After a fatal error hls.js is in no state to read another stream: a new one.
    if (L.broken) {
      hls.current?.destroy()
      hls.current = null
    }
    L.broken = false
    setEnded(false)
    speed.current.reset()
    const startAt = Math.max(0, at - L.offset)
    if (s.delivery.protocol === 'http_range') {
      hls.current?.destroy()
      hls.current = null
      v.src = s.delivery.url
      v.addEventListener('loadedmetadata', () => (v.currentTime = startAt), { once: true })
    } else if (v.canPlayType('application/vnd.apple.mpegurl') && !(await import('hls.js/light')).default.isSupported()) { // i18n-ignore: MIME type
      v.src = s.delivery.url
      v.addEventListener('loadedmetadata', () => (v.currentTime = startAt), { once: true })
    } else {
      // The light build: the server's playlists carry no alternate audio or subtitle rendition (the player draws subtitles).
      const { default: H } = await import('hls.js/light') // i18n-ignore: module name
      if (!hls.current) {
        // The loaders serve what was downloaded ahead for this episode (prefetch.ts), then the network.
        hls.current = new H({ startPosition: startAt, maxBufferLength: 30, ...memoryLoaders(H) })
        hls.current.attachMedia(v)
        // Each segment's bytes over the time it took from its first byte.
        hls.current.on(H.Events.FRAG_LOADED, (_, d) => {
          const st = d.frag.stats
          speed.current.sample(st.loaded, st.loading.end - st.loading.first)
        })
        // It stops reading for good on a fatal error: without this, « Chargement » stayed even with the network back.
        // What the <video> refused itself is its own error's to handle (onError).
        hls.current.on(H.Events.ERROR, (_, d) => {
          if (!d.fatal || v.error) return
          L.broken = true
          onLost.current('cut')
        })
      }
      hls.current.loadSource(s.delivery.url)
      hls.current.startLoad(startAt)
    }
    // The link as last known: the limit the server advised, else the probe's measure.
    const link = limit.current && limit.current > 0 ? limit.current : measuredBandwidth()
    const left = s.duration_ms ? s.duration_ms - at * 1000 : Infinity
    const hold = ahead || renew ? 0 : startBufferMs(s.output?.bitrate_bps, link, left)
    if (!hold) {
      if (L.wantPlay) void v.play().catch(() => setPlaying(false))
      return
    }
    // Held: the wait shows as the start's (waiting stays), and ends with enough, or after START_WAIT_MS.
    L.holding = true
    // A play asked before this stream came (the opening mark ends before the server answers)
    // would start it on its first segment: it waits too, the wish is kept for the end of the hold.
    if (!v.paused) v.pause()
    const since = performance.now()
    const check = () => {
      if (L.stream !== stream || !L.holding) return stop()
      if (bufferAhead(v.buffered, v.currentTime) < hold && performance.now() - since < START_WAIT_MS && !v.error) return
      L.holding = false
      stop()
      if (L.wantPlay) void v.play().catch(() => setPlaying(false))
    }
    const timer = window.setInterval(check, 200)
    const stop = () => {
      window.clearInterval(timer)
      v.removeEventListener('progress', check)
    }
    v.addEventListener('progress', check)
  }, [])

  /** What a new session declares: in « auto » under an advised limit, the link is not measured again. */
  const capsFor = useCallback(async (quality: ServerQuality) => (quality === 'auto' ? autoCapabilities(limit.current, profile()) : capabilitiesFor(quality, profile())), [])

  // A session for the current choice (start, audio, quality).
  useEffect(() => {
    const run = { live: true }
    const L = live.current
    // A new session: loading, no previous error (after the render, not during it).
    void Promise.resolve().then(() => {
      if (!run.live) return
      setWaiting(true)
      setError(null)
    })
    // The first session of an episode that follows another may be ready already (nextUp.ts).
    const prepared =
      choice.k === 0
        ? takePrepared({ itemId: o.itemId, versionId: o.versionId, audio: choice.audio, start: choice.start, quality: choice.quality, burn: burn.current ?? undefined })
        : Promise.resolve(null)
    prepared
      .then((ready) => {
        if (ready) preparedId.current = prefetchedFor.current = ready.id
        return (
          ready ??
          capsFor(choice.quality).then((capabilities) =>
            api<ApiSession>('/api/v1/playback/sessions', {
              method: 'POST',
              body: {
                item_id: o.itemId,
                version_id: o.versionId,
                start_position_ms: Math.round(choice.start * 1000),
                audio_track_id: choice.audio,
                quality: choice.quality,
                subtitle_track_id: burn.current ?? undefined,
                capabilities,
              },
            }),
          )
        )
      })
      .then((s) => {
        if (!run.live) {
          void api(`/api/v1/playback/sessions/${s.id}`, { method: 'DELETE' }).catch(() => {})
          return
        }
        L.sessionId = s.id
        L.seq = 0
        setLowered(0)
        L.hevc = sendsHevc(s)
        setSession(s)
        void attach(s, choice.start)
      })
      .catch((e) => run.live && (setError(describeError(e, 'playback')), setWaiting(false)))
    return () => {
      run.live = false
      // Positions moved: the catalogue's resume rows must be read again.
      refreshCatalogue()
      if (L.sessionId) {
        closeSession(L.sessionId, Math.round(L.position * 1000), ++L.seq)
        L.sessionId = ''
      }
    }
  }, [o.itemId, o.versionId, choice, attach, setSession, capsFor])

  // Tear down hls.js with the player.
  useEffect(
    () => () => {
      hls.current?.destroy()
      hls.current = null
    },
    [],
  )

  // Leaving the page (tab closed, reload): the last position and the stop must still reach
  // the server, or a conversion would run until the session expires.
  useEffect(() => {
    const onHide = () => {
      const L = live.current
      if (!L.sessionId) return
      const headers = { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken() }
      const base = `/api/v1/playback/sessions/${L.sessionId}`
      void fetch(`${base}/progress`, {
        method: 'PUT',
        keepalive: true,
        credentials: 'include',
        headers,
        body: JSON.stringify({ position_ms: Math.round(L.position * 1000), state: 'paused', seq: ++L.seq, client_event_at: new Date().toISOString() }),
      }).catch(() => {})
      void fetch(base, { method: 'DELETE', keepalive: true, credentials: 'include', headers }).catch(() => {})
      L.sessionId = ''
    }
    window.addEventListener('pagehide', onHide)
    return () => window.removeEventListener('pagehide', onHide)
  }, [])

  // The <video>'s events drive the position and the state.
  useEffect(() => {
    const v = video.current
    if (!v) return
    const L = live.current
    const onTime = () => {
      // Emptied for another stream: its zero is not the film's place, which must not be lost.
      if (v.readyState === 0) return
      // Going elsewhere: the stream before still tells its own place, and would bring the next jump back to it.
      if (L.going) return
      L.position = L.offset + v.currentTime
      setPosition(L.position)
      onBuffer()
    }
    // The buffered range that holds the position (a jump leaves older ranges behind).
    const onBuffer = () => {
      const b = v.buffered
      for (let i = 0; i < b.length; i++) {
        if (b.start(i) <= v.currentTime + 0.5 && v.currentTime <= b.end(i) + 0.5) {
          setBuffered(L.offset + b.end(i))
          return
        }
      }
    }
    // The player's own pauses come with its wish already changed (pause()), or while it holds a
    // start for its buffer; the end and a seek pause too. Any other pause, or a play nobody here
    // asked for, came from outside the page: the wish follows it, so the button tells the truth.
    const onPlay = () => {
      setPlaying(true)
      if (!L.wantPlay) {
        L.wantPlay = true
        setOutside((o) => ({ n: o.n + 1, play: true }))
      }
    }
    const onPause = () => {
      setPlaying(false)
      if (L.wantPlay && !L.holding && !v.ended && !v.seeking && v.readyState >= 2) {
        L.wantPlay = false
        setOutside((o) => ({ n: o.n + 1, play: false }))
      }
    }
    const onWait = () => {
      setWaiting(true)
      if (L.played && !v.seeking) L.stalled = true
    }
    const onReady = () => {
      // A start held for its buffer still loads: it is ready when it plays.
      if (L.holding) return
      // The stream before, ready again after a jump inside it, while the server restarts elsewhere.
      if (jump.current.busy) return
      L.going = false
      setWaiting(false)
      setSeekingTo(null)
      L.stalled = false
    }
    const onPlaying = () => {
      onReady()
      L.played = true
    }
    // The end may come before the length the server gives: without this, the last picture stayed, with no
    // end screen nor next episode.
    const onEnded = () => {
      const s = current.current
      if (!s) return
      const verdict = endVerdict(s, L.position)
      if (verdict === 'ended') setEnded(true)
      else if (verdict === 'unreadable') setError({ text: dict.player.engine.failed, retry: true })
      else onLost.current('short')
    }
    const onError = () => {
      if (!v.error) return
      // A cut, not a refusal to decode: the server says whether the session is still there.
      if (v.error.code === 2) return onLost.current('cut')
      // The browser said it plays HEVC and does not: H.264 for the rest of the visit, from here.
      if (L.hevc) {
        L.hevc = false
        forgetHevc()
        setChoice((c) => ({ ...c, start: L.position, k: c.k + 1 }))
        return
      }
      // The file refused: a session that ended answers so too.
      if (v.error.code === 4) return onLost.current('refused')
      setError({ text: dict.player.engine.failed, retry: true })
    }
    v.addEventListener('timeupdate', onTime)
    v.addEventListener('ended', onEnded)
    v.addEventListener('progress', onBuffer)
    v.addEventListener('play', onPlay)
    v.addEventListener('pause', onPause)
    v.addEventListener('waiting', onWait)
    v.addEventListener('playing', onPlaying)
    v.addEventListener('canplay', onReady)
    v.addEventListener('error', onError)
    return () => {
      v.removeEventListener('timeupdate', onTime)
      v.removeEventListener('ended', onEnded)
      v.removeEventListener('progress', onBuffer)
      v.removeEventListener('play', onPlay)
      v.removeEventListener('pause', onPause)
      v.removeEventListener('waiting', onWait)
      v.removeEventListener('playing', onPlaying)
      v.removeEventListener('canplay', onReady)
      v.removeEventListener('error', onError)
    }
  }, [])

  /** An administrator stopped this playback: it stops here too, says so, and never starts again by itself. */
  const stopped = useCallback(() => {
    const L = live.current
    const v = video.current
    L.sessionId = ''
    L.wantPlay = false
    // Whatever was starting (a held buffer) is over.
    L.stream++
    L.holding = false
    hls.current?.destroy()
    hls.current = null
    if (v) {
      v.pause()
      v.removeAttribute('src')
      v.load()
    }
    setOutside((o) => ({ n: o.n + 1, play: false }))
    setWaiting(false)
    setSeekingTo(null)
    setSession(null)
    setError(describeError(new ApiError(409, STOPPED, ''), 'playback'))
  }, [setSession])

  /** A new session from here, for one the server ended. */
  const reopen = useCallback((at: number) => setChoice((c) => ({ ...c, start: at, k: c.k + 1 })), [])

  /**
   * The stream broke off (a cut, a session ended while paused). The server says what became of the
   * session: its stream is read again, or a new one is opened, where the film was; a few times at
   * most, then the viewer decides. A file the browser refused is not tried again as it is.
   */
  const lost = useCallback(
    async (why: Loss) => {
      const L = live.current
      const id = L.sessionId
      const stream = L.stream
      const key = `${id}#${stream}`
      // During a jump the server restarts elsewhere, the stream before is expected to break: its answer decides.
      if (!id || asking.current === key || jump.current.busy) return
      // Paused: nothing is opened for nobody, play() comes back here.
      if (!L.wantPlay && !video.current?.error) return
      asking.current = key
      if (video.current?.error) setWaiting(true)
      const got = await askSession<ApiSession>(id, () => L.sessionId === id && L.stream === stream)
      if (asking.current === key) asking.current = ''
      if (!got || jump.current.busy) return
      if (got.is === 'stopped') return stopped()
      if (why === 'short') {
        if (!video.current?.ended) return // gone back meanwhile
        if (got.is === 'live' && got.session.output_complete) return setEnded(true)
      }
      if (got.is === 'away' || (got.is === 'live' && why === 'refused') || !again.current()) {
        setWaiting(false)
        setError(got.is === 'away' ? describeError(new ApiError(0, 'network', ''), 'playback') : { text: dict.player.engine.failed, retry: true })
        return
      }
      // Made anew: after a fatal error, hls.js and the browser's buffer are in no state to go on.
      const at = L.position
      hls.current?.destroy()
      hls.current = null
      // A conversion that stopped before the film's end will not go further: another one, as after an expiry.
      if (got.is === 'ended' || why === 'short') return reopen(at)
      setWaiting(true)
      setSession(got.session)
      void attach(got.session, at)
    },
    [attach, reopen, setSession, stopped],
  )
  useEffect(() => {
    onLost.current = (why) => void lost(why)
  }, [lost])

  // Progress every 10 s while playing, and at each pause.
  const report = useCallback((state: 'playing' | 'paused' | 'buffering') => {
    const L = live.current
    const v = video.current
    const id = L.sessionId
    if (!id) return
    // While it moves: the link's speed (segments of a conversion) and what is held ahead.
    const measured = state !== 'paused' && v ? { throughput_bps: speed.current.estimate(), buffer_ms: bufferAhead(v.buffered, v.currentTime) } : {}
    api<{ adapt?: Advice; server_behind?: boolean; lowered?: { width: number; height: number } } | undefined>(`/api/v1/playback/sessions/${id}/progress`, {
      method: 'PUT',
      body: { position_ms: Math.round(L.position * 1000), state, seq: ++L.seq, client_event_at: new Date().toISOString(), ...measured },
    })
      .then((r) => {
        if (r?.adapt) onAdvice.current(r.adapt)
        if (r?.server_behind) setServerBehind((n) => n + 1)
        // « Jamais de pause » lowered the picture: the playlist goes on by itself, the viewer is told once.
        const h = r?.lowered?.height ?? 0
        if (h) setLowered((was) => (was === h ? was : h))
      })
      .catch((e) => {
        if (!(e instanceof ApiError) || L.sessionId !== id) return
        // The session ended on the server (idle too long): start again where we are.
        if (e.code === 'session_ended') reopen(L.position)
        if (e.code === STOPPED) stopped()
      })
  }, [reopen, stopped])
  // A stall (a wait after playing, not a seek's) is said at once: it counts for the automatic quality.
  useEffect(() => {
    if (!session) return
    const state = () => (live.current.stalled ? 'buffering' : playing ? 'playing' : 'paused')
    report(state())
    if (!playing) return
    const t = window.setInterval(() => report(state()), 10_000)
    return () => window.clearInterval(t)
  }, [session, playing, waiting, report])

  // The token in the URLs expires: renew it in time (GET), keep playing where we are.
  useEffect(() => {
    if (!session?.renew_after_ms) return
    const t = window.setTimeout(() => {
      api<ApiSession>(`/api/v1/playback/sessions/${session.id}`)
        .then((s) => {
          // Ended during a long pause: no address any more, the next report opens another session.
          if (!s.delivery.url) return
          if (s.delivery.url === session.delivery.url) return setSession(s)
          setSession(s)
          void attach(s, live.current.position, true)
        })
        .catch(() => {})
    }, session.renew_after_ms)
    return () => window.clearTimeout(t)
  }, [session, attach, setSession])

  // Subtitles: fetched as WebVTT on the player clock; incomplete ones are asked again.
  const subUrl = session?.delivery.subtitles?.find((x) => x.track_id === subtitle)?.url
  useEffect(() => {
    if (!subUrl) return
    const run = { live: true, timer: 0 }
    const load = (): Promise<void> =>
      fetch(subUrl)
        .then((r) => r.text().then((body) => ({ body, complete: r.headers.get('X-Subtitles-Complete') !== 'false', wait: Number(r.headers.get('Retry-After') ?? 2) || 2 })))
        .then(({ body, complete, wait }) => {
          if (!run.live) return
          setCues(parseVtt(body))
          // Still being extracted: ask again, the body then holds more lines.
          if (!complete) run.timer = window.setTimeout(load, wait * 1000)
        })
        .catch(() => {
          if (run.live) run.timer = window.setTimeout(load, 3000)
        })
    void load()
    return () => {
      run.live = false
      window.clearTimeout(run.timer)
    }
  }, [subUrl])

  const seek = useCallback(
    (target: number) => {
      const go = (to: number, restart = false) => {
        const v = video.current
        const L = live.current
        const s = current.current
        // Not a time (a bar measured at 0 px): the server would refuse it, and dates made from it throw.
        if (!v || !s || !Number.isFinite(to)) return
        L.position = to
        setPosition(to)
        setEnded(false)
        if (L.protocol === 'http_range') {
          v.currentTime = to
          return
        }
        // One restart at a time: several jumps in a row (an arrow key pressed again and again) would each
        // cancel the one before. The last place asked for is where the next restart goes.
        if (jump.current.busy) {
          jump.current.next = to
          setSeekingTo(to)
          return
        }
        // Inside what is already produced: the player jumps on its own. Not once the server restarted
        // elsewhere: the <video> still holds the stream before.
        const rel = to - L.offset
        const end = v.seekable.length ? v.seekable.end(v.seekable.length - 1) : 0
        if (!restart && rel >= 0 && rel <= end - 1) {
          v.currentTime = rel
          return
        }
        // Further on: the server restarts the conversion there.
        setWaiting(true)
        setSeekingTo(to)
        jump.current = { busy: true, next: null }
        L.going = true
        // The stream before is gone from the server as soon as it restarts: asked for its next segments, it would
        // answer 404 until the player gave up, on a server slow to restart (16 s seen on a loaded PC, 2026-12-22).
        hls.current?.stopLoad()
        // Free again; true when the viewer went elsewhere meanwhile: that place replaces this answer.
        const moved = () => {
          const next = jump.current.next
          jump.current = { busy: false, next: null }
          if (next === null || next === to || !L.sessionId) return false
          go(next, true)
          return true
        }
        api<ApiSession>(`/api/v1/playback/sessions/${s.id}`, { method: 'PATCH', body: { position_ms: Math.round(to * 1000) } })
          .then((next) => {
            if (moved()) return
            if (L.sessionId !== s.id) {
              // Another session took over meanwhile, perhaps ready before this answer came.
              L.going = false
              setSeekingTo(null)
              if (v.readyState >= 3 && !L.holding) setWaiting(false)
              return
            }
            setSession(next)
            void attach(next, to)
          })
          .catch((e) => {
            const ended = e instanceof ApiError && e.code === 'session_ended'
            const halted = e instanceof ApiError && e.code === STOPPED
            if (!ended && !halted && moved()) return
            const at = jump.current.next ?? to
            jump.current = { busy: false, next: null }
            L.going = false
            if (L.sessionId !== s.id) return
            setSeekingTo(null)
            // A jump after a long pause, or one an administrator's stop answers: not an error of the jump.
            if (ended) return reopen(at)
            if (halted) return stopped()
            setError(describeError(e, 'playback'))
          })
      }
      go(target)
    },
    [attach, setSession, reopen, stopped],
  )

  /** Opens a session at the position reached and moves to it; the current one plays until then. */
  const switchTo = useCallback(
    async (body: Record<string, unknown>) => {
      const L = live.current
      const at = L.position
      const next = await api<ApiSession>('/api/v1/playback/sessions', {
        method: 'POST',
        body: { item_id: o.itemId, version_id: o.versionId, start_position_ms: Math.round(at * 1000), audio_track_id: choice.audio, ...body },
      })
      const old = L.sessionId
      const oldSeq = ++L.seq
      L.sessionId = next.id
      L.seq = 0
      L.hevc = sendsHevc(next)
      setSession(next)
      void attach(next, at)
      if (old) closeSession(old, Math.round(at * 1000), oldSeq)
      return next
    },
    [o.itemId, o.versionId, choice.audio, attach, setSession],
  )

  /** The server advised another limit: a session under it, from here. A refusal leaves the playback as it is. */
  const adapt = useCallback(
    async (a: Advice): Promise<void> => {
      if (adapting.current || choice.quality !== 'auto') return
      adapting.current = true
      const before = limit.current
      limit.current = a.max_bitrate_bps
      try {
        const next = await switchTo({ quality: 'auto', subtitle_track_id: burn.current ?? undefined, capabilities: await capsFor('auto') })
        carryLimit(limit.current)
        setAdapted((p) => ({ advice: a, height: next.mode === 'direct_play' ? undefined : next.output?.height, k: (p?.k ?? 0) + 1 }))
      } catch {
        limit.current = before
      } finally {
        adapting.current = false
      }
    },
    [choice.quality, switchTo, capsFor],
  )
  useEffect(() => {
    onAdvice.current = adapt
  }, [adapt])

  const burnSubtitle = useCallback(
    async (trackId: string | null): Promise<BurnOutcome> => {
      setWaiting(true)
      let next: ApiSession
      try {
        next = await switchTo({ quality: choice.quality, subtitle_track_id: trackId ?? undefined, capabilities: await capsFor(choice.quality) })
      } catch (e) {
        // Refused (every conversion slot taken…): the current playback goes on as it was.
        setWaiting(false)
        return { ok: false, text: describeError(e, 'playback').text }
      }
      if (!trackId) {
        burn.current = null
        return { ok: true }
      }
      if (next.selected?.subtitle_delivery === 'burn_in') {
        burn.current = trackId
        return { ok: true }
      }
      // Accepted without them: no encoder, HDR video… the server says why.
      burn.current = null
      const why = next.reasons.find((r) => r.code === 'subtitle_burn_in_unavailable')
      return { ok: false, text: why ? planReason(why, 'self') : dict.player.engine.notBurnt }
    },
    [choice.quality, switchTo, capsFor],
  )

  return {
    video,
    positionNow: () => live.current.offset + (video.current?.currentTime ?? 0),
    heading: () => live.current.position,
    session,
    serverBehind,
    lowered,
    position,
    playing,
    ended,
    outside,
    waiting,
    buffered,
    seekingTo,
    error,
    cues: subUrl ? cues : [],
    play: () => {
      live.current.wantPlay = true
      // The stream broke off during the pause: the video would play what is left, then wait for ever.
      if (live.current.broken) onLost.current('cut')
      // A start held for its buffer plays once it is there (attach).
      if (!live.current.holding) void video.current?.play().catch(() => {})
    },
    pause: () => {
      live.current.wantPlay = false
      video.current?.pause()
    },
    seek,
    restart: ({ audio, quality }) => {
      if (quality) {
        limit.current = null
        carryLimit(null)
        setAdapted(null)
      }
      setChoice((c) => ({ audio: audio ?? c.audio, quality: quality ?? c.quality, start: live.current.position, k: c.k + 1 }))
    },
    retry: () => reopen(live.current.position),
    setSubtitle,
    burnSubtitle,
    burnt: session?.selected?.subtitle_delivery === 'burn_in' ? (session.selected.subtitle_track_id ?? null) : null,
    adapted,
  }
}
