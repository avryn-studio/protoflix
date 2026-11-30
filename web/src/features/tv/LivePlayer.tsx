import { ChevronDown, ChevronUp, ListVideo, Maximize, Minimize, Volume1, Volume2, VolumeX, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { fmtHour } from '../../lib/tvGuide'
import type { Channel, Program } from '../../data/tv'
import { ChannelDrawer } from './ChannelDrawer'
import styles from './LivePlayer.module.css'
import { formatClock, t as dict } from '../../i18n'

type Props = {
  /** HLS playlist; null while the server prepares the stream. */
  src: string | null
  channel: Channel
  quality?: string
  /** Why the stream could not start (busy box…), shown on the curtain. */
  error?: string
  /** A word while waiting (the previous channel being released…). */
  waiting?: string
  /** What is on now and next on this channel (from the guide). */
  now: Program
  next?: Program
  /** The whole line-up, for the channel menu. */
  channels: Channel[]
  onAir: (channelId: string) => Program
  /** Channels to zap through with ↑ ↓ without leaving the player. */
  onZap: (dir: 1 | -1) => void
  onPick: (channel: Channel) => void
  /** Where the player opens from and closes to (the button pressed). */
  origin?: { x: number; y: number }
  onClose: () => void
}

/** Seconds behind the live edge from which the badge says "en différé". */
const BEHIND = 8
/** How long the opening holds at least, so it is seen; a zap is quicker. */
const OPENING_MS = 2000
const ZAP_MS = 500
const CLOSING_MS = 520

const fmtLag = (s: number) => `−${formatClock(s)}`

/**
 * The live player. Same grammar as the film player: the picture is the
 * stage, the chrome is light on it and fades when the pointer rests.
 *
 * It opens at once from the button pressed: an iris on black, the channel's
 * logo coming into focus while the stream gets ready, then the curtain lifts
 * on the picture and the "En direct" badge lands in the corner. Paused or
 * rewound, the badge turns into "En différé −0:42", one click from live.
 * Closing runs the iris back and fades the sound.
 */
export function LivePlayer({ src, channel, quality, error, waiting, now: program, next, channels, onAir, onZap, onPick, origin, onClose }: Props) {
  const root = useRef<HTMLDivElement>(null)
  const video = useRef<HTMLVideoElement>(null)
  const live = useRef<() => number | null>(() => null)
  // Whether the picture of this stream is running.
  const [playingSrc, setPlayingSrc] = useState<string | null>(null)
  const [failedSrc, setFailedSrc] = useState<string | null>(null)
  const playing = src !== null && playingSrc === src
  const failed = !!error || (src !== null && failedSrc === src)
  // The opening holds a moment for each channel, however fast the stream comes.
  const [heldFor, setHeldFor] = useState<string | null>(null)
  const firstOpening = useRef(true)
  const lifted = playing && heldFor === channel.id
  const [paused, setPaused] = useState(false)
  const [muted, setMuted] = useState(false)
  // Muted by the browser's autoplay rule, not by the viewer.
  const [forcedMute, setForcedMute] = useState(false)
  const [volume, setVolume] = useState(1)
  const [lag, setLag] = useState(0)
  const [shown, setShown] = useState(true)
  const [full, setFull] = useState(false)
  const [menu, setMenu] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const [clock, setClock] = useState(() => Date.now())
  const idle = useRef(0)

  // Chrome shows on movement and fades after a few quiet seconds.
  const wake = useCallback(() => {
    setShown(true)
    window.clearTimeout(idle.current)
    idle.current = window.setTimeout(() => setShown(false), 3200)
  }, [])
  useEffect(() => {
    idle.current = window.setTimeout(() => setShown(false), 3200)
    return () => window.clearTimeout(idle.current)
  }, [])

  useEffect(() => {
    const ms = firstOpening.current ? OPENING_MS : ZAP_MS
    firstOpening.current = false
    const t = window.setTimeout(() => setHeldFor(channel.id), ms)
    return () => window.clearTimeout(t)
  }, [channel.id])

  // The viewer wants the picture running (false only after their own pause).
  const wantPlay = useRef(true)
  const startPlaying = useCallback((el: HTMLVideoElement) => {
    el.play().catch((e: unknown) => {
      // Only a real autoplay refusal mutes; a play() interrupted by the next
      // load (zapping) is retried when the stream is ready.
      if (!(e instanceof DOMException) || e.name !== 'NotAllowedError') return
      el.muted = true
      setMuted(true)
      setForcedMute(true)
      el.play().catch(() => {})
    })
  }, [])

  /* ---------- Stream ---------- */
  useEffect(() => {
    const el = video.current
    if (!el || !src) return
    wantPlay.current = true
    const hlsRef: { destroy: () => void } = { destroy: () => {} }
    const ctl = new AbortController()
    const native = () => {
      if (!el.canPlayType('application/vnd.apple.mpegurl')) return setFailedSrc(src) // i18n-ignore: MIME type
      el.src = src
      live.current = () => (el.seekable.length ? el.seekable.end(el.seekable.length - 1) : null)
      startPlaying(el)
    }
    // hls.js (light: one variant of MPEG-TS, no other audio, subtitles or keys) wherever Media Source Extensions exist: recent Chrome also
    // claims native HLS but plays nothing from MPEG-TS segments.
    // i18n-ignore: module name
    import('hls.js/light').then(({ default: Hls }) => {
      if (ctl.signal.aborted) return
      if (!Hls.isSupported()) return native()
      const hls = new Hls({
        lowLatencyMode: false,
        liveSyncDurationCount: 2,
        backBufferLength: 180,
        xhrSetup: (xhr) => {
          xhr.withCredentials = true
        },
      })
      // A live stream hiccups: recover quietly, and only give up when it repeats.
      let recoveries = 0
      hls.on(Hls.Events.ERROR, (_e, data) => {
        if (!data.fatal) return
        console.warn('[live] hls', data.type, data.details, data.error?.message ?? '')
        if (recoveries++ < 3) {
          if (data.type === Hls.ErrorTypes.MEDIA_ERROR) hls.recoverMediaError()
          else hls.startLoad()
          return
        }
        setFailedSrc(src)
      })
      // Only a picture that really moves counts as recovered: a stream the
      // browser cannot decode would otherwise loop here for ever.
      el.addEventListener('playing', () => (recoveries = 0), { signal: ctl.signal })
      hls.loadSource(src)
      hls.attachMedia(el)
      hls.on(Hls.Events.MANIFEST_PARSED, () => startPlaying(el))
      live.current = () => hls.liveSyncPosition
      hlsRef.destroy = () => hls.destroy()
    })
    return () => {
      ctl.abort()
      hlsRef.destroy()
      live.current = () => null
      el.removeAttribute('src')
      el.load()
    }
  }, [src, startPlaying])

  // How far behind live we are, and the wall clock, twice a second.
  useEffect(() => {
    const t = window.setInterval(() => {
      const el = video.current
      const edge = live.current()
      if (el && edge != null) setLag(Math.max(0, edge - el.currentTime))
      // Safety net: an interrupted play() is never retried by the browser.
      if (el && wantPlay.current && el.paused && el.readyState >= 2) startPlaying(el)
      setClock(Date.now())
    }, 500)
    return () => window.clearInterval(t)
  }, [startPlaying])

  /* ---------- Controls ---------- */
  const toggle = () => {
    const el = video.current
    if (!el) return
    if (menu) {
      setMenu(false)
      return
    }
    wantPlay.current = el.paused
    if (el.paused) startPlaying(el)
    else el.pause()
    wake()
  }
  const goLive = () => {
    const el = video.current
    const edge = live.current()
    if (!el) return
    if (edge != null) el.currentTime = edge
    wantPlay.current = true
    startPlaying(el)
    wake()
  }
  const setVol = (v: number) => {
    const el = video.current
    if (!el) return
    const x = Math.min(1, Math.max(0, v))
    el.volume = x
    el.muted = x === 0
    setVolume(x)
    setMuted(x === 0)
  }
  const toggleMute = () => {
    const el = video.current
    if (!el) return
    el.muted = !el.muted
    setMuted(el.muted)
    setForcedMute(false)
  }
  const fullscreen = () => {
    if (document.fullscreenElement) void document.exitFullscreen()
    else void root.current?.requestFullscreen?.()
  }
  useEffect(() => {
    const on = () => setFull(!!document.fullscreenElement)
    document.addEventListener('fullscreenchange', on)
    return () => document.removeEventListener('fullscreenchange', on)
  }, [])

  // Closing: the sound fades, the iris runs back to the button, then we leave.
  const leave = () => {
    if (leaving) return
    if (document.fullscreenElement) void document.exitFullscreen()
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return onClose() // i18n-ignore: media query
    setLeaving(true)
    const el = video.current
    if (el) {
      const from = el.volume
      const start = performance.now()
      const step = (t: number) => {
        const k = Math.min(1, (t - start) / (CLOSING_MS * 0.8))
        el.volume = from * (1 - k)
        if (k < 1) requestAnimationFrame(step)
      }
      requestAnimationFrame(step)
    }
    window.setTimeout(onClose, CLOSING_MS)
  }

  const keys = useRef<(e: KeyboardEvent) => void>(() => {})
  useEffect(() => {
    keys.current = (e) => {
      const inField = e.target instanceof HTMLInputElement
      const k = e.key.toLowerCase()
      if (k === 'escape' && menu) setMenu(false)
      else if (k === 'escape' && !document.fullscreenElement) leave()
      else if (inField) return // typing in the channel search
      else if (k === ' ' || k === 'k') toggle()
      else if (k === 'm') toggleMute()
      else if (k === 'f') fullscreen()
      else if (k === 'c') setMenu((m) => !m)
      else if (k === 'arrowup') onZap(-1)
      else if (k === 'arrowdown') onZap(1)
      else if (k === 'l' || k === 'end') goLive()
      else return
      e.preventDefault()
      e.stopPropagation()
      wake()
    }
  })
  useEffect(() => {
    const on = (e: KeyboardEvent) => keys.current(e)
    // Capture: the TV page's own ↑ ↓ zapping must not run underneath.
    window.addEventListener('keydown', on, true)
    root.current?.focus()
    return () => window.removeEventListener('keydown', on, true)
  }, [])

  // The page behind must not scroll or show its scrollbar.
  useEffect(() => {
    const html = document.documentElement
    const before = html.style.overflow
    html.style.overflow = 'hidden'
    return () => {
      html.style.overflow = before
    }
  }, [])

  /* ---------- Display ---------- */
  const behind = lifted && (lag > BEHIND || paused)
  const span = Math.max(1, program.end - program.start)
  const progress = Math.min(1, Math.max(0, (clock - lag * 1000 - program.start) / span))
  const edge = Math.min(1, Math.max(0, (clock - program.start) / span))
  const VolIcon = muted || volume === 0 ? VolumeX : volume < 0.5 ? Volume1 : Volume2
  const tl = dict.tv.player

  return createPortal(
    <div
      className={styles.root}
      ref={root}
      tabIndex={-1}
      role="dialog"
      aria-modal="true"
      aria-label={tl.label(channel.name)}
      data-lifted={lifted || undefined}
      data-leaving={leaving || undefined}
      data-shown={(lifted && (shown || paused || menu)) || failed || undefined}
      style={
        {
          '--ch': channel.color,
          '--ox': origin ? `${origin.x}px` : '50%',
          '--oy': origin ? `${origin.y}px` : '50%',
        } as CSSProperties
      }
      onPointerMove={wake}
    >
      <video
        ref={video}
        className={styles.video}
        playsInline
        onClick={toggle}
        onPlaying={() => {
          if (src) setPlayingSrc(src)
          setPaused(false)
        }}
        onCanPlay={(e) => {
          if (wantPlay.current && e.currentTarget.paused) startPlaying(e.currentTarget)
        }}
        onPause={() => setPaused(true)}
        onPlay={() => setPaused(false)}
        onVolumeChange={(e) => {
          if (!leaving) setMuted(e.currentTarget.muted)
        }}
      />
      <span className={styles.glow} aria-hidden="true" />

      {/* Lights down: the channel alone on black until the picture comes. */}
      <div className={styles.curtain} key={channel.id} data-ready={playing || undefined}>
        <span className={styles.curtainAura} aria-hidden="true" />
        <span className={styles.curtainMark} aria-hidden="true">
          {channel.logo ? <img src={channel.logo} alt="" /> : <b>{channel.short}</b>}
        </span>
        <p className={styles.curtainChannel}>
          <span className="tabular">{channel.number}</span> · {channel.name}
        </p>
        <p className={styles.curtainTitle}>{program.title}</p>
        {failed ? (
          <p className={styles.curtainError} role="alert">
            {error || tl.failed}
          </p>
        ) : (
          <>
            <span className={styles.curtainLine} aria-hidden="true">
              <span />
            </span>
            {waiting && <p className={styles.curtainWait}>{waiting}</p>}
          </>
        )}
      </div>

      {/* ---------- Top: the badge takes the corner ---------- */}
      <header className={styles.top}>
        {lifted && (
          <button
            className={styles.badge}
            data-behind={behind || undefined}
            onClick={behind ? goLive : undefined}
            aria-label={behind ? tl.behindLabel(fmtLag(lag)) : tl.live}
          >
            <span className={styles.badgeDot} aria-hidden="true" />
            <span className={styles.badgeText}>{behind ? tl.behind : tl.live}</span>
            {behind && <span className={`${styles.badgeLag} tabular`}>{fmtLag(lag)}</span>}
            {behind && (
              <span className={styles.badgeBack} aria-hidden="true">
                {tl.backToLive}
              </span>
            )}
          </button>
        )}

        <div className={styles.channel}>
          <span className={styles.channelMark} aria-hidden="true">
            {channel.logo ? <img src={channel.logo} alt="" /> : channel.short}
          </span>
          <span className={styles.channelText}>
            <b>
              <span className="tabular">{channel.number}</span> · {channel.name}
            </b>
            {quality && <small>{quality === 'auto' ? tl.autoQuality : quality.toUpperCase()}</small>}
          </span>
        </div>

        <button className={styles.close} onClick={leave} aria-label={tl.close}>
          <X size={22} />
        </button>
      </header>

      {/* Always reachable before the picture comes: leave, or pick another channel. */}
      {!lifted && (
        <div className={styles.earlyTools}>
          <button className={styles.ctl} onClick={() => setMenu((m) => !m)} aria-label={tl.pickChannel} aria-expanded={menu}>
            <ListVideo size={21} />
          </button>
          <button className={styles.ctl} onClick={leave} aria-label={tl.close}>
            <X size={22} />
          </button>
        </div>
      )}

      {/* ---------- Bottom: the programme, as it runs ---------- */}
      <div className={styles.bottom}>
        <div className={styles.now}>
          <p className={styles.nowTitle}>{program.title}</p>
          {program.subtitle && <p className={styles.nowSub}>{program.subtitle}</p>}
        </div>

        <div className={styles.timeline}>
          <span className="tabular">{fmtHour(program.start)}</span>
          <span className={styles.track} aria-hidden="true">
            <span className={styles.trackEdge} style={{ transform: `scaleX(${edge})` }} />
            <span className={styles.trackFill} style={{ transform: `scaleX(${progress})` }} />
            <span className={styles.trackHead} style={{ left: `${progress * 100}%` }} />
          </span>
          <span className="tabular">{fmtHour(program.end)}</span>
        </div>

        <div className={styles.bar}>
          <div className={styles.group}>
            <button className={styles.playBtn} data-playing={!paused || undefined} onClick={toggle} aria-label={paused ? tl.play : tl.pause}>
              <span className={styles.morph} aria-hidden="true" />
            </button>
            <div className={styles.volume}>
              <button className={styles.ctl} onClick={toggleMute} aria-label={muted ? tl.unmute : tl.mute}>
                <VolIcon size={21} />
              </button>
              <input
                type="range"
                min={0}
                max={1}
                step={0.01}
                value={muted ? 0 : volume}
                onChange={(e) => setVol(Number(e.target.value))}
                className={styles.volRange}
                style={{ '--v': muted ? 0 : volume } as CSSProperties}
                aria-label={tl.volume}
              />
            </div>
            {next && (
              <span className={styles.next}>
                {tl.next} <span className="tabular">{fmtHour(next.start)}</span> · {next.title}
              </span>
            )}
          </div>
          <div className={styles.group}>
            <button className={styles.ctl} onClick={() => onZap(-1)} aria-label={tl.previousChannel}>
              <ChevronUp size={22} />
            </button>
            <button className={styles.ctl} onClick={() => onZap(1)} aria-label={tl.nextChannel}>
              <ChevronDown size={22} />
            </button>
            <button className={styles.channelsBtn} data-on={menu || undefined} onClick={() => setMenu((m) => !m)} aria-expanded={menu}>
              <ListVideo size={19} aria-hidden="true" /> {dict.tv.channels}
            </button>
            <button className={styles.ctl} onClick={fullscreen} aria-label={full ? tl.exitFullscreen : tl.fullscreen}>
              {full ? <Minimize size={21} /> : <Maximize size={21} />}
            </button>
          </div>
        </div>
      </div>

      {forcedMute && muted && lifted && (
        <button className={styles.unmute} onClick={toggleMute}>
          <VolumeX size={18} aria-hidden="true" /> {tl.soundOn}
        </button>
      )}

      {/* Zapping: the number lands big in the corner, like on a set-top box. */}
      {lifted && (
        <div className={styles.osd} key={`osd-${channel.id}`} aria-hidden="true">
          <span className={`${styles.osdNum} tabular`}>{channel.number}</span>
          <span className={styles.osdName}>{channel.name}</span>
        </div>
      )}

      {menu && (
        <ChannelDrawer
          channels={channels}
          current={channel.id}
          onAir={onAir}
          clock={clock}
          onPick={(c) => {
            onPick(c)
            setMenu(false)
          }}
          onClose={() => setMenu(false)}
        />
      )}
    </div>,
    document.body,
  )
}
