import { Clapperboard, Play, ShieldCheck, Volume2, VolumeX, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Photo } from '../../components/Photo'
import { trailersFor } from '../../lib/titleInfo'
import type { TitleDetail, Trailer } from '../../data/titles'
import { setPref, usePrefs } from '../../lib/account'
// `t` is the title in these components: the dictionary goes by another name here.
import { getLocale, t as i18n } from '../../i18n'
import styles from './Trailer.module.css'

/** Privacy-enhanced embed: no YouTube cookies until the viewer interacts with the video. */
const embed = (id: string, opts: Record<string, string | number>) =>
  // i18n-ignore: URL
  `https://www.youtube-nocookie.com/embed/${id}?${new URLSearchParams(Object.entries(opts).map(([k, v]) => [k, String(v)]))}`

/** YouTube player options in the viewer's language; original versions get subtitles in it. */
const langParams = (tr: Trailer, language: 'fr' | 'en') => ({
  hl: language,
  cc_lang_pref: language,
  ...(tr.lang === 'VO' && language === 'fr' ? { cc_load_policy: 1 } : {}),
})

/** Before anything is loaded from YouTube: say so, and let the viewer choose. */
function Consent({ t, onAllow }: { t: TitleDetail; onAllow: (always: boolean) => void }) {
  return (
    <div className={styles.consent}>
      <span className={styles.consentArt} aria-hidden="true">
        <Photo name={t.backdrop ?? t.poster} kind={t.backdrop ? (t.backdropKind ?? 'backdrop') : 'poster'} sizes="1280px" fallback={t.artwork} focusX={t.focusX} focusY={0.25} className={styles.fill} />
      </span>
      <div className={styles.consentBody}>
        <span className={styles.consentIcon} aria-hidden="true">
          <ShieldCheck size={22} />
        </span>
        <p className={styles.consentTitle}>{i18n.title.trailer.consentTitle}</p>
        <p className={styles.consentText}>{i18n.title.trailer.consentText}</p>
        <div className={styles.consentActions}>
          <button className={styles.primary} onClick={() => onAllow(false)}>
            <Play size={16} fill="currentColor" strokeWidth={0} aria-hidden="true" /> {i18n.title.trailer.play}
          </button>
          <button className={styles.secondary} onClick={() => onAllow(true)}>
            {i18n.title.trailer.alwaysAllow}
          </button>
        </div>
      </div>
    </div>
  )
}

/** Theater: the page dims to the title's colour, the trailer takes the stage. */
export function TrailerTheater({ t, start, onClose }: { t: TitleDetail; start: number; onClose: () => void }) {
  const prefs = usePrefs()
  const list = trailersFor(t, getLocale())
  const [index, setIndex] = useState(start)
  const [allowedOnce, setAllowedOnce] = useState(false)
  const allowed = prefs.trailers === 'allow' || allowedOnce
  const tr = list[Math.min(index, list.length - 1)]

  useEffect(() => {
    const on = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', on)
    document.documentElement.style.overflow = 'hidden'
    return () => {
      window.removeEventListener('keydown', on)
      document.documentElement.style.overflow = ''
    }
  }, [onClose])

  return (
    <div className={styles.theater} role="dialog" aria-label={i18n.title.trailer.of(t.title)} onClick={onClose} style={{ '--tint': t.tint } as CSSProperties}>
      <div className={styles.stage} onClick={(e) => e.stopPropagation()}>
        <header className={styles.stageHead}>
          <span className={styles.stageKicker}>
            <Clapperboard size={14} aria-hidden="true" /> {i18n.title.trailer.button}
          </span>
          <span className={styles.stageTitle}>
            {t.title} · {tr.title}
          </span>
          <button className={styles.close} onClick={onClose} aria-label={i18n.common.close}>
            <X size={20} />
          </button>
        </header>
        <div className={styles.screen} key={tr.id}>
          {tr.source === 'local' ? (
            // A file of the library: played by the browser itself, nothing to ask.
            <video className={styles.frame} src={tr.src} controls autoPlay playsInline aria-label={`${t.title} · ${tr.title}`} />
          ) : allowed ? (
            <iframe
              className={styles.frame}
              src={embed(tr.id, { autoplay: 1, rel: 0, playsinline: 1, iv_load_policy: 3, ...langParams(tr, getLocale()) })}
              title={`${t.title} · ${tr.title}`}
              allow="autoplay; encrypted-media; picture-in-picture; fullscreen"
              allowFullScreen
            />
          ) : (
            <Consent
              t={t}
              onAllow={(always) => {
                if (always) setPref('trailers', 'allow')
                setAllowedOnce(true)
              }}
            />
          )}
        </div>
        {list.length > 1 && (
          <div className={styles.picker} role="tablist" aria-label={i18n.title.trailer.others}>
            {list.map((x, i) => (
              <button key={x.id} role="tab" aria-selected={i === index} className={styles.pick} onClick={() => setIndex(i)} style={{ '--i': i } as CSSProperties}>
                <span className={styles.pickArt} style={{ '--fx': `${20 + i * 30}%` } as CSSProperties}>
                  <Photo name={t.backdrop} kind={t.backdropKind ?? 'backdrop'} sizes="200px" fallback={t.artwork} focusX={(20 + i * 30) / 100} className={styles.fill} />
                  <Play size={14} fill="currentColor" strokeWidth={0} className={styles.pickIcon} aria-hidden="true" />
                </span>
                <span className={styles.pickText}>
                  {x.title}
                  <small>{x.label ?? x.lang}</small>
                </span>
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

/** Commands to the embedded YouTube player (iframe API, enabled with enablejsapi=1). */
const command = (frame: HTMLIFrameElement | null, func: string, args: unknown[] = []) =>
  frame?.contentWindow?.postMessage(JSON.stringify({ event: 'command', func, args }), '*')

/**
 * Behind the title, muted and looped, fading in over the key art.
 * A local trailer (file next to the title) is preferred: plain video, no
 * player interface at all. Otherwise the YouTube trailer, once the viewer has
 * allowed YouTube: it is only shown while actually playing (after YouTube's
 * title has faded), hidden again just before each loop, cropped at the edges
 * and never hoverable. That goes against YouTube's terms on covering its
 * player; the server owner decides (setting on the account page).
 */
export function HeroTrailer({ t, paused }: { t: TitleDetail; paused: boolean }) {
  const prefs = usePrefs()
  const sorted = trailersFor(t, getLocale())
  const local = sorted.find((x) => x.source === 'local' && x.src)
  // No transcoding for a background: if this browser can't play the file as is, it's skipped.
  const localOk = !!local && typeof document !== 'undefined' && document.createElement('video').canPlayType(local.mime ?? 'video/mp4') !== ''
  const remote = !localOk && prefs.trailers === 'allow' ? sorted.find((x) => x.source === 'youtube') : undefined
  const enabled = prefs.heroTrailer && (localOk || !!remote)

  const [mounted, setMounted] = useState(false)
  const [visible, setVisible] = useState(false)
  const [muted, setMuted] = useState(true)
  const [offscreen, setOffscreen] = useState(false)
  const video = useRef<HTMLVideoElement>(null)
  const frame = useRef<HTMLIFrameElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const reveal = useRef(0)

  // A few seconds on the key art first.
  useEffect(() => {
    if (!enabled) return
    const id = window.setTimeout(() => setMounted(true), 3500)
    return () => window.clearTimeout(id)
  }, [enabled])

  useEffect(() => {
    const el = box.current
    if (!el) return
    const io = new IntersectionObserver(([e]) => setOffscreen(e.intersectionRatio < 0.35), { threshold: [0, 0.35, 1] })
    io.observe(el)
    return () => io.disconnect()
  }, [mounted])

  // YouTube reports its state and time: show only mid-play, hide before the loop restarts.
  useEffect(() => {
    if (!remote || !mounted) return
    const onMessage = (e: MessageEvent) => {
      if (!String(e.origin).includes('youtube')) return
      let data: { info?: { playerState?: number; currentTime?: number; duration?: number } }
      try {
        data = typeof e.data === 'string' ? JSON.parse(e.data) : e.data
      } catch {
        return
      }
      const info = data?.info
      if (!info) return
      if (info.playerState !== undefined && info.playerState !== 1) {
        window.clearTimeout(reveal.current)
        setVisible(false)
      }
      if (info.playerState === 1) {
        window.clearTimeout(reveal.current)
        reveal.current = window.setTimeout(() => setVisible(true), 2600)
      }
      if (info.currentTime !== undefined && info.duration && info.duration - info.currentTime < 2.2) setVisible(false)
    }
    window.addEventListener('message', onMessage)
    return () => {
      window.removeEventListener('message', onMessage)
      window.clearTimeout(reveal.current)
    }
  }, [remote, mounted])

  useEffect(() => {
    if (localOk) {
      const v = video.current
      if (!v) return
      if (offscreen || paused) v.pause()
      else void v.play().catch(() => {})
    } else command(frame.current, offscreen || paused ? 'pauseVideo' : 'playVideo')
  }, [offscreen, paused, mounted, localOk])

  if (!enabled || !mounted) return null
  return (
    <>
      <div className={styles.heroVideo} ref={box} data-ready={visible && !offscreen ? '' : undefined} aria-hidden="true">
        {localOk ? (
          <video ref={video} className={styles.heroFile} src={local!.src} muted={muted} loop playsInline autoPlay preload="auto" onPlaying={() => setVisible(true)} />
        ) : (
          <iframe
            ref={frame}
            className={styles.heroFrame}
            src={embed(remote!.id, {
              autoplay: 1,
              mute: 1,
              controls: 0,
              loop: 1,
              playlist: remote!.id,
              rel: 0,
              playsinline: 1,
              iv_load_policy: 3,
              disablekb: 1,
              fs: 0,
              enablejsapi: 1,
              origin: window.location.origin,
              hl: getLocale(),
              cc_load_policy: 0,
            })}
            title={i18n.title.trailer.background(t.title, remote!.title)}
            allow="autoplay; encrypted-media"
            tabIndex={-1}
            onLoad={() => {
              frame.current?.contentWindow?.postMessage(JSON.stringify({ event: 'listening', id: 1 }), '*')
              // Safety net: if YouTube never reports its state, show the video anyway.
              reveal.current = window.setTimeout(() => setVisible(true), 6000)
            }}
          />
        )}
      </div>
      {visible && (
        <button
          className={styles.sound}
          onClick={() => {
            if (!localOk) command(frame.current, muted ? 'unMute' : 'mute')
            setMuted((m) => !m)
          }}
          aria-label={muted ? i18n.title.trailer.unmute : i18n.title.trailer.mute}
        >
          {muted ? <VolumeX size={18} /> : <Volume2 size={18} />}
          <span>{muted ? i18n.title.trailer.muted : i18n.title.trailer.soundOn}</span>
        </button>
      )}
    </>
  )
}

/** Trailers and extras as cards: opening one starts the theater on it. */
export function Extras({ t, onOpen }: { t: TitleDetail; onOpen: (i: number) => void }) {
  const list = trailersFor(t, getLocale())
  if (!list.length) return null
  const local = list.some((x) => x.source === 'local')
  const remote = list.some((x) => x.source === 'youtube')
  const note = local && remote ? i18n.title.trailer.extrasNoteBoth : local ? i18n.title.trailer.extrasNoteLocal : i18n.title.trailer.extrasNote
  return (
    <section aria-labelledby="extras-title">
      <header className={styles.extrasHead}>
        <h2 id="extras-title">{i18n.title.trailer.extras}</h2>
        <span>{note}</span>
      </header>
      <div className={styles.extras}>
        {list.map((x, i) => (
          <button key={x.id} className={styles.extra} onClick={() => onOpen(i)} style={{ '--i': i, '--fx': `${15 + i * 30}%` } as CSSProperties}>
            <span className={styles.extraArt}>
              <span className={styles.extraZoom}>
                <Photo name={t.backdrop} kind={t.backdropKind ?? 'backdrop'} sizes="420px" fallback={t.artwork} focusX={(15 + i * 30) / 100} focusY={0.3} className={styles.fill} />
              </span>
              <span className={styles.extraShade} />
              <span className={styles.extraPlay} aria-hidden="true">
                <Play size={20} fill="currentColor" strokeWidth={0} />
              </span>
              {(x.label ?? (x.ordered ? '' : x.lang)) && <span className={styles.extraLang}>{x.label ?? x.lang}</span>}
            </span>
            <span className={styles.extraTitle}>{x.title}</span>
          </button>
        ))}
      </div>
    </section>
  )
}
