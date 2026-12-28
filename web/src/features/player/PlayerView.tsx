/*
 * The player's view: picture, controls, panels and overlays. It draws one
 * Engine (a real file through a server session) or the demo's own clock.
 */
import { ArrowLeft, Captions, Gauge, Info, ListVideo, Maximize, Minimize, RotateCcw, RotateCw, SkipForward, TvMinimalPlay, Volume1, Volume2, VolumeX } from 'lucide-react'
import { lazy, Suspense, useEffect, useReducer, useRef, useState } from 'react'
import type { CSSProperties, MouseEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import { playerPath, titlePath } from '../../lib/routes'
import { markerAt } from '../../lib/library'
import type { TitleDetail } from '../../data/titles'
import { EpisodesDrawer } from './EpisodesDrawer'
import { Shortcuts } from './Shortcuts'
import { Credits, EndScreen, Intro, Mark, PauseScreen, Preparing, Ripple, Toast, VolumeHud } from './overlays'
import { KeepLanguage } from './KeepLanguage'
import { SettingsSheet } from './panels'
import type { SubPrefs, Tab } from './panels'
import { prefs as accountPrefs, setPref, usePrefs } from '../../lib/account'
import { chaptersFor, cues, fmtTime, plan, qualities, serverChapters } from './playback'
import type { Playing, QualityId } from './playback'
import { Scrubber } from './Scrubber'
import { usePageTitle } from '../../lib/title'
import { bandWait, planOf, serverQualities } from './serverPlayback'
import type { Band, Engine, ServerQuality } from './serverPlayback'
import type { Plan } from './playback'
import type { ApiVersion } from '../../lib/library'
import styles from './Player.module.css'
import { startTracks } from './startTracks'
import { adaptMessage, autoNow } from './adaptive'
import { applyVolume, MAX_VOLUME } from './boost'
import { chained, chosenSubtitles, playerClosed, playerOpened, remember, sittingNow } from './chain'
import { planReason } from '../../api/errors'
import { getCasting, openPicker, useCasting } from '../../lib/remote'
import { remoteText } from '../../lib/remoteText'

const DoctorPanel = lazy(() => import('../doctor/DoctorPanel').then((m) => ({ default: m.DoctorPanel })))
const TogetherPanel = lazy(() => import('../together/TogetherPanel').then((m) => ({ default: m.TogetherPanel })))
const PlayerSurfaces = lazy(() => import('../surfaces/Placements').then((m) => ({ default: m.PlayerSurfaces })))
import { useDemoClock } from './demoPlayback'
import { useActiveModules } from '../../lib/catalog'
import { useTogether } from '../together/useTogether'
import type { Together } from '../together/useTogether'
import { formatLeft, formatNumber, formatTime, t as dict } from '../../i18n'

const cueLang = (label: string) => (label.startsWith('Anglais') ? 'en' : 'fr') // i18n-ignore: matches the demo's track labels

const minutes = (s: number) => formatLeft(Math.round(s / 60))
/** 1,5 — a playback speed. */
const rate = (s: number) => formatNumber(s, 2)

export type ServerEngine = Engine & {
  version?: ApiVersion
  /** The preferred subtitles are an image track: offered, not burnt in until chosen here. */
  offerSub?: number
  /** The first tracks, chosen from the account's languages (pickTracks). */
  start?: { audio: number; sub: number }
  /** What is playing (an episode, or the film): the context of the modules' player surfaces. */
  itemId?: string
  /** The next episode made ready ahead (nextUp.ts): its details, then its session during the countdown. */
  next?: { warm: () => void; prepare: (follows?: string) => void; drop: () => void }
}

/** Until the server has answered, the info panel says only that. */
const pendingPlan = (): Plan => ({
  mode: 'remux',
  label: dict.player.plan.preparing,
  video: { source: '…', output: '…', kept: true },
  audio: { source: '…', output: '…', kept: true },
  reasons: [dict.player.plan.preparingReason],
  bitrate: '—',
})

type Seek = { dir: -1 | 1; seconds: number; k: number }

/** Seconds before the next episode starts by itself. */
const NEXT_IN = 5


/** A translation over the line written in the picture: placed on the film's own picture, whatever the window's shape. */
function BandCue({ text, band, video, size, lang }: { text: string; band: Band; video: HTMLVideoElement | null; size: string; lang: string }) {
  const shape = video?.videoWidth && video.videoHeight ? video.videoWidth / video.videoHeight : 16 / 9
  return (
    <div className={styles.bandBox}>
      <div className={styles.bandPicture} style={{ '--shape': shape } as CSSProperties}>
        <p
          className={styles.band}
          data-size={size}
          lang={lang}
          style={{ bottom: `${band.bottom}%`, left: `${band.center}%`, minWidth: `${band.width}%`, minHeight: `${band.height}%`, maxWidth: `${2 * Math.min(band.center, 100 - band.center)}%` }}
        >
          {text}
        </p>
      </div>
    </div>
  )
}

export function Player({ t, now, available, engine }: { t: TitleDetail; now: Playing; available?: number; engine?: ServerEngine }) {
  usePageTitle(now.subtitle ? `${now.title} · ${now.subtitle}` : now.title)
  const navigate = useNavigate()
  const active = useActiveModules()
  const doctorOn = active.has('playback.doctor') // i18n-ignore: module id
  const togetherOn = active.has('playback.together') // i18n-ignore: module id
  // In a room (ADR 0064), the person's jumps go to the room too.
  const room = useRef<Together | null>(null)

  const [intro, setIntro] = useState(() => !chained()) // the next episode in a row: straight in
  const [playing, setPlaying] = useState(true)
  // Volume, sound cut, speed and quality set during this stay carry on to the next episodes (chain.ts).
  const [stay0] = useState(sittingNow)
  const [speed, setSpeed] = useState(stay0.speed ?? 1)
  const [preparing, setPreparing] = useState<string | null>(null)
  const account = usePrefs()
  // Two engines behind one shape: a real file through the server, or the demo's clock.
  const demo = useDemoClock({
    start: now.start,
    duration: now.duration,
    active: !engine,
    running: playing && !intro && !preparing,
    speed,
    skipIntro: account.skipIntro && !!now.episode,
  })
  const position = engine ? engine.position : demo.position
  const setPosition = (v: number | ((x: number) => number)) => {
    // From where the film is going: several presses may come before the page is drawn again.
    const n = typeof v === 'function' ? v(engine?.heading() ?? position) : v
    if (!Number.isFinite(n)) return
    if (engine) engine.seek(n)
    else demo.seek(n)
    if (room.current?.active) room.current.userSeek(n)
  }
  const [volume, setVolume] = useState(stay0.volume ?? 0.8)
  const [muted, setMuted] = useState(stay0.muted ?? false)
  const [sheet, setSheet] = useState<Tab | null>(null)
  const [drawer, setDrawer] = useState(false)
  const [help, setHelp] = useState(false)
  const [start] = useState(() => engine?.start ?? startTracks(t, accountPrefs.get()))
  const [audio, setAudio] = useState(start.audio)
  const [sub, setSub] = useState(engine?.offerSub !== undefined ? -1 : start.sub)
  const prefs: SubPrefs = { size: account.subSize, background: account.subBackground }
  const [quality, setQuality] = useState<QualityId | ServerQuality>(engine ? (stay0.quality ?? 'auto') : 'original')
  const [awake, setAwake] = useState(true)
  const [lingering, setLingering] = useState(false)
  const [full, setFull] = useState(false)
  const [stayCredits, setStayCredits] = useState(false)
  const [seek, setSeek] = useState<Seek | null>(null)
  const [hud, setHud] = useState<{ v: number; k: number } | null>(null)
  const [toast, setToast] = useState<{ text: string; k: number } | null>(null)
  const [wall, setWall] = useState(() => Date.now())
  const timers = useRef<Record<string, number>>({})

  const later = (name: string, ms: number, fn: () => void) => {
    window.clearTimeout(timers.current[name])
    timers.current[name] = window.setTimeout(fn, ms)
  }

  const ended = position >= now.duration - (engine ? 0.5 : 0) || !!engine?.ended
  const live = playing && !ended && !intro && !preparing
  const p = engine
    ? engine.session
      ? planOf(engine.session, engine.version?.video?.[0], engine.version?.audio?.[audio])
      : pendingPlan()
    : plan(t, audio, quality as QualityId)
  // The pill at the top says what the title page said: kept, sound converted, or converted.
  const seal = !p.video.kept ? dict.player.plan.seal.converted : !p.audio.kept ? dict.player.plan.seal.sound : dict.player.plan.seal.original
  // A real file: its own chapters (none: one span, nothing named).
  const chapters = engine ? serverChapters(engine.version?.chapters, now.duration) : chaptersFor(now.duration, !!now.episode)
  const nextEp = now.next ? playerPath(t.id, now.next.season, now.next.ep.n) : null
  // Credits timing is only known in the demo; a real episode moves on when it ends.
  const credits = !engine && !!nextEp && account.autoplayNext && !stayCredits && position >= now.duration - 20
  const panelOpen = sheet !== null || drawer

  // Opening: the mark holds the black screen, then hands over to the picture.
  useEffect(() => {
    playerOpened()
    const id = window.setTimeout(() => setIntro(false), 2600)
    const tick = window.setInterval(() => setWall(Date.now()), 15_000)
    const all = timers.current
    return () => {
      window.clearTimeout(id)
      window.clearInterval(tick)
      Object.values(all).forEach((x) => window.clearTimeout(x))
      playerClosed()
    }
  }, [])
  // The controls and the pointer go away by themselves once the picture is there, even if the
  // mouse never moves (an episode that started on its own).
  useEffect(() => {
    if (intro) return
    window.clearTimeout(timers.current.sleep)
    timers.current.sleep = window.setTimeout(() => setAwake(false), 2800)
  }, [intro])

  // Played or paused from outside the page: the wish follows, so the button and the screen agree.
  const outsideN = engine?.outside.n ?? 0
  useEffect(() => {
    if (outsideN && engine) setPlaying(engine.outside.play)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [outsideN])

  // A real file: the player's wish (play or pause) goes to the <video>.
  useEffect(() => {
    if (!engine) return
    if (live) engine.play()
    else engine.pause()
    // engine changes identity on every position update; only the wish matters.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [live, !!engine])
  useEffect(() => {
    const v = engine?.video.current
    if (!v) return
    applyVolume(v, volume)
    v.muted = muted
    // In a room the rate is the room's (a little off to catch up with it): left alone.
    if (!room.current?.active) v.playbackRate = speed
  }, [engine, volume, muted, speed])

  // A real episode: the next one a few seconds after its closing credits begin (the server's
  // marker), or after its end when they are not known; unless refused.
  const markers = engine?.version?.markers
  const creditsMark = engine && nextEp ? markerAt(markers, 'credits', position) : undefined
  const [creditsAt, setCreditsAt] = useState<number | null>(null)
  const creditsStart = creditsMark ? creditsMark.start_ms / 1000 : null
  useEffect(() => {
    if (creditsStart !== null) setCreditsAt(creditsStart)
  }, [creditsStart])
  const inCredits = creditsAt !== null && position >= creditsAt
  // In the credits it runs only while playing: a pause holds it (the button stays), playing again starts it over.
  const countdown = !!engine && (ended || (inCredits && live)) && !!nextEp && account.autoplayNext && !stayCredits
  const [leftNext, setLeftNext] = useState(NEXT_IN)
  // The countdown is when the next episode is opened on the server: it is ready when it comes.
  // It follows the session still playing here, which the server keeps beside it.
  const prepareNext = engine?.next?.prepare
  const playingId = engine?.session?.id
  useEffect(() => {
    if (countdown) prepareNext?.(playingId)
  }, [countdown, prepareNext, playingId])
  useEffect(() => {
    if (!countdown) return
    const t0 = Date.now()
    const id = window.setInterval(() => {
      const left = Math.max(0, NEXT_IN - (Date.now() - t0) / 1000)
      setLeftNext(left)
      if (left === 0) navigate(nextEp!, { replace: true })
    }, 100)
    return () => {
      window.clearInterval(id)
      setLeftNext(NEXT_IN)
    }
  }, [countdown, nextEp, navigate])

  // Credits ran out: straight into the next episode.
  useEffect(() => {
    if (ended && credits && nextEp) navigate(nextEp, { replace: true })
  }, [ended, credits, nextEp, navigate])

  useEffect(() => {
    const onChange = () => setFull(!!document.fullscreenElement)
    document.addEventListener('fullscreenchange', onChange)
    return () => document.removeEventListener('fullscreenchange', onChange)
  }, [])

  // Any movement brings the controls back (and steps out of the pause screen, which returns when idle again).
  const wake = () => {
    setAwake(true)
    window.clearTimeout(timers.current.sleep)
    timers.current.sleep = window.setTimeout(() => setAwake(false), 2800)
    if (lingering) setLingering(false)
    if (!live && !ended) later('linger', 5000, () => setLingering(true))
  }

  const shown = (awake || !live || panelOpen) && !intro && !credits && !lingering

  /* ---------- Actions ---------- */
  const tv = dict.player.view
  const say = (text: string) => {
    setToast({ text, k: Date.now() })
    later('toast', 2200, () => setToast(null))
  }
  const together = useTogether(
    {
      media: engine?.itemId ? { item_id: engine.itemId, title_id: t.id, season: now.episode?.season, episode: now.episode?.ep.n } : undefined,
      playing,
      setPlaying,
      position,
      positionNow: engine?.positionNow,
      seekLocal: (s) => engine?.seek(s),
      waiting: !!engine?.waiting,
      video: engine?.video.current,
      say,
    },
    togetherOn && !!engine,
  )
  room.current = together
  // In a room, the picture comes at once: the mark would hold this screen behind the others.
  useEffect(() => {
    if (together.active) setIntro(false)
  }, [together.active])
  // Preferred subtitles in image form: say they are there, and what choosing them costs.
  const offer = engine?.offerSub
  const offered = useRef(false)
  useEffect(() => {
    if (offer === undefined || intro || offered.current) return
    offered.current = true
    setToast({ text: tv.offerSub(t.file.subtitles[offer]), k: Date.now() })
    later('toast', 6000, () => setToast(null))
    // later is a plain helper, stable in effect; the offer is said once.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [offer, intro])
  // The automatic quality changed the stream: said once, with why and to what.
  const adapted = engine?.adapted
  useEffect(() => {
    if (!adapted) return
    setToast({ text: adaptMessage(adapted.advice, adapted.height), k: Date.now() })
    later('toast', 4000, () => setToast(null))
    // later is a plain helper, stable in effect; each change is said once.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [adapted])
  // The server's processor will not keep up: said once at the start of each session that
  // forecast it, then whenever the player waits for the conversion, at most every two minutes.
  const slowSaid = useRef({ session: '', at: 0 })
  const slowReason = engine?.session?.reasons.find((r) => r.code === 'server_too_slow')
  const slowSession = slowReason ? engine?.session?.id : undefined
  useEffect(() => {
    if (!slowSession || !slowReason || slowSaid.current.session === slowSession) return
    slowSaid.current = { session: slowSession, at: Date.now() }
    setToast({ text: planReason(slowReason), k: Date.now() })
    later('toast', 7000, () => setToast(null))
    // later is a plain helper, stable in effect; the forecast is said once per session.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [slowSession])
  const lowered = engine?.lowered ?? 0
  useEffect(() => {
    if (!lowered) return
    setToast({ text: tv.lowered(lowered), k: Date.now() })
    later('toast', 6000, () => setToast(null))
    // later is a plain helper, stable in effect; said once per new height.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lowered])
  const behind = engine?.serverBehind ?? 0
  useEffect(() => {
    if (!behind || Date.now() - slowSaid.current.at < 120_000) return
    slowSaid.current.at = Date.now()
    setToast({ text: tv.serverBehind, k: Date.now() })
    later('toast', 6000, () => setToast(null))
    // later is a plain helper, stable in effect; said at most every two minutes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [behind])
  // « Lire sur… » (ADR 0044): the film waits here while the TV opens it, and this page gives way once it is there.
  const casting = useCasting()
  const picking = casting.picker !== null
  const heldForTv = useRef(false)
  const sentFrom = useRef(casting.started.n)
  const playingNow = useRef(playing)
  useEffect(() => {
    playingNow.current = playing
  }, [playing])
  const moved = casting.started
  const movedSeen = useRef(moved.n)
  const itemId = engine?.itemId
  useEffect(() => {
    if (movedSeen.current === moved.n) return
    movedSeen.current = moved.n
    if (moved.itemId === itemId) navigate(titlePath(t.id), { replace: true })
  }, [moved, itemId, navigate, t.id])
  // Asked of a TV: paused here. Window closed and nothing went to the TV: the film goes on here if it was playing.
  const asking = casting.step.at === 'sending' || casting.step.at === 'waiting' || casting.step.at === 'opening'
  useEffect(() => {
    if (!asking) return
    heldForTv.current ||= playingNow.current
    setPlaying(false)
  }, [asking])
  const settled = !picking && casting.step.at === 'idle'
  useEffect(() => {
    if (!settled || !heldForTv.current) return
    heldForTv.current = false
    if (getCasting().started.n === sentFrom.current) setPlaying(true)
  }, [settled])
  const castProblem = casting.step.at === 'failed' && !picking ? casting.step.problem : null
  useEffect(() => {
    if (!castProblem) return
    setToast({ text: remoteText().problem[castProblem].title, k: Date.now() })
    later('toast', 6000, () => setToast(null))
    // later is a plain helper, stable in effect; said once.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [castProblem])
  const sendToTv = () => {
    if (!itemId) return
    setSheet(null)
    setDrawer(false)
    sentFrom.current = casting.started.n
    const ms = Math.round((engine?.positionNow?.() ?? position) * 1000)
    openPicker({ itemId, parentId: now.episode ? t.id : undefined, title: t.title, subtitle: now.subtitle, positionMs: ms })
  }
  const prepare = (label: string, ms = 900) => {
    setPreparing(label)
    later('prepare', ms, () => setPreparing(null))
  }
  const toggle = () => {
    if (intro) return setIntro(false)
    if (ended) setPosition(0)
    const next = !live
    setPlaying(next)
    setLingering(false)
    // A long pause brings up what you're watching.
    if (!next) later('linger', 5000, () => setLingering(true))
    else window.clearTimeout(timers.current.linger)
  }
  const skip = (dir: -1 | 1) => {
    setPosition((x) => Math.max(0, Math.min(now.duration, x + dir * 10)))
    setSeek((s) => ({ dir, seconds: s && s.dir === dir ? s.seconds + 10 : 10, k: s && s.dir === dir ? s.k : Date.now() }))
    later('seek', 750, () => setSeek(null))
    wake()
  }
  // Above 1, the sound is amplified (boost.ts), up to MAX_VOLUME.
  const changeVolume = (v: number) => {
    const x = Math.round(Math.max(0, Math.min(MAX_VOLUME, v)) * 100) / 100
    setVolume(x)
    setMuted(x === 0)
    remember({ volume: x, muted: x === 0 })
    setHud({ v: x, k: Date.now() })
    later('hud', 900, () => setHud(null))
  }
  const toggleMute = () => {
    setMuted((m) => !m)
    remember({ muted: !muted })
    setHud({ v: muted ? volume : 0, k: Date.now() })
    later('hud', 900, () => setHud(null))
  }
  // The whole page, not this view: it is made again for each episode, and full screen stays
  // from one to the next. Leaving the player's page ends it (PlayerPage).
  const fullscreen = () => {
    if (document.fullscreenElement) void document.exitFullscreen()
    else void document.documentElement.requestFullscreen?.()
  }
  const setPrefs = (next: SubPrefs) => {
    setPref('subSize', next.size)
    setPref('subBackground', next.background)
  }
  const pickAudio = (i: number) => {
    if (i === audio) return
    setAudio(i)
    if (engine) {
      remember({ audio: engine.version?.audio?.[i]?.language })
      say(tv.audio(t.file.audio[i].split(' · ')[0]))
      engine.restart({ audio: engine.version?.audio?.[i]?.id })
      return
    }
    const next = plan(t, i, quality as QualityId)
    say(tv.audio(t.file.audio[i].split(' · ')[0]))
    if (next.audio.kept !== p.audio.kept) prepare(next.audio.kept ? tv.backToSource : tv.convertingAudio)
  }
  const pickSub = (i: number) => {
    const label = i < 0 ? tv.subsOff : tv.subs(t.file.subtitles[i])
    if (!engine) {
      setSub(i)
      say(label)
      return
    }
    const track = i >= 0 ? engine.version?.subtitles?.[i] : undefined
    const before = sub
    setSub(i)
    // An image track (PGS, VobSub) is burnt into the picture: a new session from here.
    if (track?.subtitle_format === 'bitmap') {
      say(tv.burning)
      void engine.burnSubtitle(track.id).then((r) => {
        if (r.ok) {
          // In the picture now: no text track on top.
          engine.setSubtitle(null)
          remember({ subtitles: chosenSubtitles(track) })
          return say(label)
        }
        // Refused: what was shown before stays (the playback in progress went on).
        setSub(before)
        say(tv.notBurnt(`${r.text.charAt(0).toLowerCase()}${r.text.slice(1)}`))
      })
      return
    }
    // Leaving an image track: back to a picture without it, then the text track (if any) on top.
    if (engine.burnt) {
      void engine.burnSubtitle(null).then((r) => {
        if (!r.ok) {
          setSub(before)
          return say(tv.unchanged(`${r.text.charAt(0).toLowerCase()}${r.text.slice(1)}`))
        }
        engine.setSubtitle(track?.id ?? null)
        remember({ subtitles: chosenSubtitles(track) })
        say(label)
      })
      return
    }
    if (track && !engine.session?.delivery.subtitles?.some((x) => x.track_id === track.id)) {
      setSub(before)
      say(tv.subsUnavailable)
      return
    }
    engine.setSubtitle(track?.id ?? null)
    remember({ subtitles: chosenSubtitles(track) })
    say(label)
  }
  const pickQuality = (q: QualityId | ServerQuality) => {
    if (q === quality) return
    setQuality(q)
    if (engine) {
      remember({ quality: q as ServerQuality })
      say(tv.quality(serverQualities().find((x) => x.id === q)?.label ?? q))
      engine.restart({ quality: q as ServerQuality })
      return
    }
    say(tv.quality(qualities().find((x) => x.id === q)?.label ?? q))
    prepare(q === 'original' ? tv.backToOriginal : tv.reencoding, 1200)
  }
  const pickSpeed = (s: number) => {
    setSpeed(s)
    remember({ speed: s })
    say(s === 1 ? tv.normalSpeed : tv.speed(rate(s)))
  }
  const openSheet = (tab: Tab) => {
    setDrawer(false)
    setSheet((x) => (x === tab ? null : tab))
  }
  const back = () => navigate(titlePath(t.id), { viewTransition: true })
  // « Annuler » the countdown: the next episode prepared for it is closed.
  const stay = () => {
    setStayCredits(true)
    engine?.next?.drop()
  }
  // A pointer on a way to the next episode: its details are read ahead.
  const warmNext = engine?.next?.warm

  // Click plays or pauses, double-click on a side seeks, in the middle goes full screen.
  const onStageClick = (e: MouseEvent) => {
    if (panelOpen) {
      setSheet(null)
      setDrawer(false)
      return
    }
    if (e.detail > 1) return
    later('click', 220, toggle)
  }
  const onStageDouble = (e: MouseEvent) => {
    window.clearTimeout(timers.current.click)
    const x = e.clientX / window.innerWidth
    if (x < 0.33) skip(-1)
    else if (x > 0.67) skip(1)
    else fullscreen()
  }

  /* ---------- Keyboard ---------- */
  const keys = useRef<(e: KeyboardEvent) => void>(() => {})
  useEffect(() => {
    keys.current = (e: KeyboardEvent) => {
      if (intro) {
        setIntro(false)
        return
      }
      // The shortcuts list is a dialog: it owns the keyboard while open.
      if (help || picking) return
      const inField = e.target instanceof Element && e.target.closest('input, [role="slider"]') // i18n-ignore: CSS selector
      if (inField && e.key.startsWith('Arrow')) return
      const k = e.key.toLowerCase()
      if (k === ' ' || k === 'k') toggle()
      else if (k === 'arrowleft' || k === 'j') skip(-1)
      else if (k === 'arrowright' || k === 'l') skip(1)
      else if (k === 'arrowup') changeVolume((muted ? 0 : volume) + 0.05)
      else if (k === 'arrowdown') changeVolume((muted ? 0 : volume) - 0.05)
      else if (k === 'm') toggleMute()
      else if (k === 'f') fullscreen()
      else if (k === 'c') pickSub(sub >= 0 ? -1 : Math.max(0, t.file.subtitles.indexOf('Français'))) // i18n-ignore: the demo's track label
      else if (k === 'i') openSheet('info')
      else if (k === '?') setHelp(true)
      else if (k === 'n' && nextEp) navigate(nextEp, { replace: true })
      else if (k === 'escape' && panelOpen) {
        setSheet(null)
        setDrawer(false)
      } else return
      e.preventDefault()
      wake()
    }
  })
  useEffect(() => {
    const on = (e: KeyboardEvent) => keys.current(e)
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [])

  /* ---------- Derived display ---------- */
  const subLabel = sub >= 0 ? t.file.subtitles[sub] : null
  const lines = subLabel ? cues[cueLang(subLabel)] : []
  const cueIndex = Math.floor(position / 4)
  const clockNow = engine?.video.current?.currentTime ?? 0
  const realCue = engine ? engine.cues.find((c) => clockNow >= c.start && clockNow <= c.end) : undefined
  const band = subLabel && !intro ? realCue?.band : undefined
  // `timeupdate` comes four times a second: the line a band hides would be seen until the next one.
  const [, look] = useReducer((n: number) => n + 1, 0)
  const wait = engine && subLabel ? bandWait(engine.cues, clockNow) : undefined
  useEffect(() => {
    if (wait === undefined || wait > 1) return
    const v = engine?.video.current
    if (!v || v.paused) return
    const id = setTimeout(look, Math.max((wait / (v.playbackRate || 1)) * 1000, 10))
    return () => clearTimeout(id)
  }, [wait, engine])
  const cue = engine
    ? subLabel && !intro
      ? (realCue?.text ?? null)
      : null
    : subLabel && !intro && position % 4 < 3 && (!subLabel.includes('forcés') || cueIndex % 5 === 2) // i18n-ignore: the demo's track label
      ? lines[cueIndex % lines.length]
      : null
  // Opening credits: the server's marker on a real episode, the demo's fixed window otherwise.
  const introMark = engine ? markerAt(markers, 'intro', position) : undefined
  const intro50 = engine ? !!introMark : now.episode && position >= 50 && position < 110
  const skipTo = introMark ? introMark.end_ms / 1000 : 110
  // « Passer les intros » chosen in the account: the opening credits are skipped once (going back
  // into them afterwards is the viewer's choice, and stays).
  const skipped = useRef<number | null>(null)
  useEffect(() => {
    if (!engine || !account.skipIntro || !introMark || skipped.current === introMark.start_ms) return
    skipped.current = introMark.start_ms
    engine.seek(introMark.end_ms / 1000)
  }, [engine, account.skipIntro, introMark])
  const left = (now.duration - position) / speed
  const endsAt = formatTime(wall + left * 1000)
  const effVolume = muted ? 0 : volume
  const VolIcon = effVolume === 0 ? VolumeX : effVolume < 0.5 ? Volume1 : Volume2

  return (
    <div
      className={styles.player}
      style={{ '--ambient': t.tint } as CSSProperties}
      data-shown={shown || undefined}
      data-intro={intro || undefined}
      data-lingering={lingering || undefined}
      data-credits={credits || undefined}
      data-ended={(ended && !credits) || undefined}
      // Moving the pointer means reaching for the controls: the opening mark steps aside at once
      // (otherwise the first click only ends it, and is lost).
      onPointerMove={() => {
        if (intro) setIntro(false)
        wake()
      }}
      onPointerDown={() => {
        if (intro) setIntro(false)
        wake()
      }}
      onWheel={(e) => {
        if (panelOpen) return
        changeVolume(effVolume - Math.sign(e.deltaY) * 0.05)
      }}
    >
      {/* The picture (the demo shows the key art; the server will stream the file here). */}
      <div className={styles.stage} onClick={onStageClick} onDoubleClick={onStageDouble} aria-hidden="true">
        <div className={styles.frame}>
          <div className={styles.picture} data-live={live || undefined} data-video={engine ? '' : undefined}>
            {engine && <video ref={engine.video} className={styles.video} playsInline preload="auto" />}
            {engine ? null : t.backdrop ? (
              <Photo
                name={t.backdrop}
                kind={t.backdropKind ?? 'backdrop'}
                sizes="100vw"
                fallback={t.artwork}
                focusX={now.episode?.ep.focusX ?? t.focusX}
                focusY={0.25}
                eager
                className={styles.fillAbs}
              />
            ) : (
              <span className={styles.posterStage}>
                <Photo name={t.poster} kind="poster" sizes="40vw" fallback={t.artwork} eager className={styles.posterFrame} />
              </span>
            )}
          </div>
        </div>
        <span className={styles.glow} />
        <span className={styles.dim} />
      </div>

      {intro && <Intro t={t} now={now} />}
      {lingering && !live && !ended && <PauseScreen t={t} now={now} endsAt={endsAt} remaining={minutes(left)} />}
      {credits && <Credits t={t} now={now} to={nextEp!} progress={(position - (now.duration - 20)) / 20} onDismiss={() => setStayCredits(true)} />}
      {countdown && (
        <Credits t={t} now={now} to={nextEp!} progress={1 - leftNext / NEXT_IN} seconds={Math.ceil(leftNext)} stayLabel={dict.common.cancel} onDismiss={stay} />
      )}
      {ended && !credits && !countdown && (!now.episode || !!engine) && (
        <EndScreen t={t} next={nextEp ?? undefined} onReplay={() => { setPosition(0); setPlaying(true) }} onBack={back} />
      )}
      {seek && <Ripple dir={seek.dir} seconds={seek.seconds} k={seek.k} />}
      {hud && <VolumeHud value={hud.v} k={hud.k} />}
      {toast && <Toast text={toast.text} k={toast.k} />}
      {preparing && <Preparing label={preparing} />}
      {engine && !preparing && !intro && !engine.error && engine.waiting && (
        <Preparing label={engine.session ? dict.common.loading : tv.serverPreparing} />
      )}
      {engine?.error && (
        <div className={styles.failure} role="alert">
          <p>{engine.error.text}</p>
          <span>
            {engine.error.retry && (
              <button className={styles.failureRetry} onClick={engine.retry}>
                {dict.common.retry}
              </button>
            )}
            <button className={styles.failureBack} onClick={back}>
              {tv.backToTitle}
            </button>
          </span>
        </div>
      )}

      {cue && band && <BandCue text={cue} band={band} video={engine!.video.current} size={prefs.size} lang={cueLang(subLabel!)} key={realCue!.start} />}
      {cue && !band && (
        <p className={styles.cue} data-size={prefs.size} data-bg={prefs.background || undefined} key={engine ? cue : cueIndex} lang={cueLang(subLabel!)}>
          {cue}
        </p>
      )}

      {/* ---------- Top ---------- */}
      <header className={styles.top}>
        <button className={styles.back} onClick={back} aria-label={tv.backTo(t.title)}>
          <ArrowLeft size={22} />
        </button>
        <div className={styles.heading}>
          {t.logo ? <Mark t={t} className={styles.topMark} /> : <h1 className={styles.title}>{now.title}</h1>}
          {now.subtitle && <p className={styles.subtitle}>{now.subtitle}</p>}
        </div>
        {available && (
          <span className={styles.downloading}>
            <span className={styles.downloadingDot} aria-hidden="true" />
            {tv.downloading(Math.round(available * 100))}
          </span>
        )}
        <button className={styles.mode} data-mode={p.mode} data-kept={p.video.kept || undefined} onClick={() => openSheet('info')} aria-label={`${seal} · ${p.label}`}>
          <span className={styles.modeDot} aria-hidden="true" />
          {seal}
          {speed !== 1 && <span className={styles.modeSpeed}>×{rate(speed)}</span>}
        </button>
      </header>

      {intro50 && !credits && (
        <button className={styles.moment} onClick={() => setPosition(skipTo)}>
          <span className={styles.momentFill} />
          {tv.skipIntro}
          <SkipForward size={16} fill="currentColor" strokeWidth={0} aria-hidden="true" />
        </button>
      )}
      {creditsMark && !countdown && (
        <button className={styles.moment} onPointerEnter={warmNext} onFocus={warmNext} onClick={() => navigate(nextEp!, { replace: true })}>
          <span className={styles.momentFill} />
          {tv.nextEpisode}
          <SkipForward size={16} fill="currentColor" strokeWidth={0} aria-hidden="true" />
        </button>
      )}

      {/* ---------- Bottom ---------- */}
      <div className={styles.bottom}>
        <Scrubber
          t={t}
          position={position}
          duration={now.duration}
          chapters={chapters}
          focusX={now.episode?.ep.focusX ?? t.focusX}
          available={available}
          buffered={engine?.buffered}
          preview={engine ? 'time' : 'frames'}
          previews={engine?.version?.previews}
          pending={engine?.seekingTo}
          onSeek={(x) => setPosition(available ? Math.min(x, available * now.duration - 5) : x)}
        />

        <div className={styles.bar}>
          <div className={styles.group}>
            <button className={styles.playBtn} data-playing={live || undefined} onClick={toggle} aria-label={live ? tv.pause : tv.play}>
              <span className={styles.morph} aria-hidden="true" />
            </button>
            <button className={styles.ctl} onClick={() => skip(-1)} aria-label={tv.back10}>
              <RotateCcw size={21} className={styles.spinBack} />
              <span className={styles.ten}>10</span>
            </button>
            <button className={styles.ctl} onClick={() => skip(1)} aria-label={tv.forward10}>
              <RotateCw size={21} className={styles.spinFwd} />
              <span className={styles.ten}>10</span>
            </button>
            <div className={styles.volume}>
              <button className={styles.ctl} onClick={toggleMute} aria-label={muted ? tv.unmute : tv.mute}>
                <VolIcon size={21} />
              </button>
              <input
                type="range"
                min={0}
                max={MAX_VOLUME}
                step={0.01}
                value={effVolume}
                onChange={(e) => changeVolume(Number(e.target.value))}
                className={styles.volRange}
                style={{ '--v': effVolume / MAX_VOLUME, '--one': 1 / MAX_VOLUME } as CSSProperties}
                aria-label={tv.volume}
                aria-valuetext={`${Math.round(effVolume * 100)} %`}
              />
            </div>
            <span className={`${styles.time} tabular`}>
              {fmtTime(position)}
              <span className={styles.of}> / {fmtTime(now.duration)}</span>
            </span>
            <span className={styles.endsAt}>{tv.endsAt(endsAt)}</span>
          </div>

          <div className={styles.group}>
            {nextEp && (
              <Link to={nextEp} replace className={styles.ctlWide} onPointerEnter={warmNext} onFocus={warmNext}>
                <SkipForward size={18} fill="currentColor" strokeWidth={0} aria-hidden="true" />
                <span className={styles.ctlLabel}>{tv.nextEpisode}</span>
              </Link>
            )}
            {t.seasons && (
              <button
                className={styles.ctl}
                data-on={drawer || undefined}
                onClick={() => {
                  setSheet(null)
                  setDrawer((d) => !d)
                }}
                aria-label={tv.episodes}
                aria-expanded={drawer}
              >
                <ListVideo size={21} />
              </button>
            )}
            <button className={styles.ctl} data-on={sheet === 'tracks' || undefined} data-badge={sub >= 0 || undefined} onClick={() => openSheet('tracks')} aria-label={tv.tracks} aria-expanded={sheet === 'tracks'}>
              <Captions size={22} />
            </button>
            <button className={styles.ctl} data-on={sheet === 'quality' || undefined} onClick={() => openSheet('quality')} aria-label={tv.qualitySpeed} aria-expanded={sheet === 'quality'}>
              <Gauge size={21} />
            </button>
            <button className={styles.ctl} data-on={sheet === 'info' || undefined} onClick={() => openSheet('info')} aria-label={tv.info} aria-expanded={sheet === 'info'}>
              <Info size={21} />
            </button>
            {itemId && (
              <button className={styles.ctl} onClick={sendToTv} aria-label={remoteText().open} aria-haspopup="dialog">
                <TvMinimalPlay size={21} />
              </button>
            )}
            <button className={styles.ctl} onClick={fullscreen} aria-label={full ? tv.exitFullscreen : tv.fullscreen}>
              {full ? <Minimize size={21} /> : <Maximize size={21} />}
            </button>
          </div>
        </div>
      </div>

      {sheet && (
        <SettingsSheet
          tab={sheet}
          onTab={setSheet}
          t={t}
          audio={audio}
          sub={sub}
          prefs={prefs}
          quality={quality}
          speed={speed}
          plan={p}
          onAudio={pickAudio}
          onSub={pickSub}
          onPrefs={setPrefs}
          onQuality={pickQuality}
          onSpeed={pickSpeed}
          qualityList={engine ? autoNow(serverQualities(), engine.adapted) : undefined}
          extra={
            engine?.itemId ? (
              <Suspense fallback={null}>
                <PlayerSurfaces itemId={engine.itemId} position={position} />
                {engine.session && togetherOn && <TogetherPanel together={together} />}
                {engine.session && doctorOn && <DoctorPanel sessionId={engine.session.id} />}
              </Suspense>
            ) : undefined
          }
          keep={
            engine
              ? {
                  audio: <KeepLanguage kind="audio" language={engine.version?.audio?.[audio]?.language} />,
                  subtitles: sub >= 0 ? <KeepLanguage kind="subtitles" language={engine.version?.subtitles?.[sub]?.language} /> : null,
                }
              : undefined
          }
          chapters={chapters}
          position={position}
          onSeek={(s) => {
            setPosition(s)
            setSheet(null)
          }}
          onClose={() => setSheet(null)}
        />
      )}
      {help && <Shortcuts onClose={() => setHelp(false)} />}
      {drawer && t.seasons && <EpisodesDrawer t={t} now={now} onClose={() => setDrawer(false)} />}
    </div>
  )
}
