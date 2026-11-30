import { ChevronsLeft, ChevronsRight, Play, RotateCcw, Volume1, Volume2, VolumeX, X } from 'lucide-react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import type { TitleDetail } from '../../data/titles'
import { mediaSrc } from '../../lib/media'
import type { Playing } from './playback'
import styles from './Player.module.css'
import { t as dict, typesetTitle } from '../../i18n'

/** The title's mark: its logo when there is one, else its name set large. */
export function Mark({ t, className }: { t: TitleDetail; className?: string }) {
  return t.logo ? (
    <img {...mediaSrc(t.logo, 'logo')} sizes="520px" alt={t.title} className={`${styles.logo} ${className ?? ''}`} decoding="async" />
  ) : (
    <span className={`${styles.wordmark} ${className ?? ''}`}>{typesetTitle(t.title)}</span>
  )
}

/** Lights down: the title's mark alone on black, then the picture comes up behind it. */
export function Intro({ t, now }: { t: TitleDetail; now: Playing }) {
  return (
    <div className={styles.intro} aria-hidden="true">
      <Mark t={t} className={styles.introMark} />
      {now.subtitle && <p className={styles.introSub}>{now.subtitle}</p>}
      <span className={styles.introLine} />
    </div>
  )
}

/** After a few seconds of pause: what you're watching, and when it would end. */
export function PauseScreen({ t, now, endsAt, remaining }: { t: TitleDetail; now: Playing; endsAt: string; remaining: string }) {
  return (
    <div className={styles.pauseScreen} aria-hidden="true">
      <p className={styles.pauseKicker}>{dict.player.overlays.watching}</p>
      <Mark t={t} className={styles.pauseMark} />
      {now.subtitle && <p className={styles.pauseEpisode}>{now.subtitle}</p>}
      <p className={styles.pauseSynopsis}>{t.synopsis}</p>
      <p className={styles.pauseTime}>{dict.player.overlays.remainingEndsAt(remaining, endsAt)}</p>
    </div>
  )
}

/** Credits: the episode shrinks to a corner, the next one counts down beside it. */
export function Credits({
  t,
  now,
  to,
  progress,
  seconds,
  stayLabel = dict.player.overlays.watchCredits,
  onDismiss,
}: {
  t: TitleDetail
  now: Playing
  to: string
  progress: number
  /** Seconds before the next episode starts by itself (shown when known). */
  seconds?: number
  stayLabel?: string
  onDismiss: () => void
}) {
  const next = now.next!
  const r = 26
  const c = 2 * Math.PI * r
  const to2 = dict.player.overlays
  return (
    <div className={styles.credits} role="status" aria-live="polite">
      <p className={styles.creditsKicker}>{seconds !== undefined ? to2.nextIn(seconds) : to2.nextEpisode}</p>
      <p className={styles.creditsTitle}>
        <span className={styles.creditsEp}>{to2.episodeShort(next.season, next.ep.n)}</span>
        {next.ep.title}
      </p>
      <Link to={to} replace className={styles.creditsThumb} style={{ '--fx': `${Math.round(next.ep.focusX * 100)}%` } as CSSProperties}>
        <span className={styles.creditsArt}>
          <Photo name={t.backdrop} kind={t.backdropKind ?? 'backdrop'} sizes="560px" fallback={t.artwork} focusX={next.ep.focusX} focusY={0.3} className={styles.fillAbs} />
        </span>
        <span className={styles.creditsPlay}>
          <svg viewBox="0 0 60 60" className={styles.ring} aria-hidden="true">
            <circle cx="30" cy="30" r={r} className={styles.ringTrack} />
            <circle cx="30" cy="30" r={r} className={styles.ringFill} strokeDasharray={c} strokeDashoffset={c * (1 - progress)} />
          </svg>
          <Play size={22} fill="currentColor" strokeWidth={0} aria-hidden="true" />
        </span>
        <span className={styles.creditsRuntime}>{next.ep.runtime}</span>
      </Link>
      <div className={styles.creditsActions}>
        <Link to={to} replace className={styles.creditsGo}>
          <Play size={16} fill="currentColor" strokeWidth={0} aria-hidden="true" />
          {to2.playNow}
        </Link>
        <button className={styles.creditsStay} onClick={onDismiss}>
          {stayLabel}
        </button>
      </div>
    </div>
  )
}

/** The last frame: back to the page, from the top, or on to the next episode. */
export function EndScreen({ t, next, onReplay, onBack }: { t: TitleDetail; next?: string; onReplay: () => void; onBack: () => void }) {
  return (
    <div className={styles.endScreen} role="status">
      <Mark t={t} className={styles.pauseMark} />
      <p className={styles.endText}>{dict.player.overlays.finished}</p>
      <div className={styles.creditsActions}>
        {next && (
          <Link to={next} replace className={styles.creditsGo}>
            <Play size={16} fill="currentColor" strokeWidth={0} aria-hidden="true" />
            {dict.player.overlays.nextEpisode}
          </Link>
        )}
        <button className={next ? styles.creditsStay : styles.creditsGo} onClick={onReplay}>
          <RotateCcw size={16} aria-hidden="true" />
          {dict.player.overlays.replay}
        </button>
        <button className={styles.creditsStay} onClick={onBack}>
          {dict.player.overlays.backToPage}
        </button>
      </div>
    </div>
  )
}

/** Seek feedback on the side it went, the seconds adding up on repeated presses. */
export function Ripple({ dir, seconds, k }: { dir: -1 | 1; seconds: number; k: number }) {
  return (
    <div className={styles.ripple} data-dir={dir > 0 ? 'fwd' : 'back'} key={k} aria-hidden="true">
      <span className={styles.rippleWave} />
      <span className={styles.rippleLabel}>
        {dir < 0 && <ChevronsLeft size={26} className={styles.rippleArrows} />}
        {dict.units.seconds(seconds)}
        {dir > 0 && <ChevronsRight size={26} className={styles.rippleArrows} />}
      </span>
    </div>
  )
}

export function VolumeHud({ value, k }: { value: number; k: number }) {
  const Icon = value === 0 ? VolumeX : value < 0.5 ? Volume1 : Volume2
  return (
    // Above 100 % (amplified, boost.ts): the bar stays full and takes the title's tone.
    <div className={styles.volHud} key={k} data-boost={value > 1 || undefined} aria-hidden="true">
      <span className={styles.volHudBar}>
        <span style={{ transform: `scaleY(${Math.min(1, value)})` }} />
      </span>
      <Icon size={18} />
      <span className="tabular">{Math.round(value * 100)}</span>
    </div>
  )
}

export function Toast({ text, k }: { text: string; k: number }) {
  return (
    <div className={styles.toast} key={k} role="status">
      {text}
    </div>
  )
}

/** While the server prepares a new stream (quality or track change). */
export function Preparing({ label }: { label: string }) {
  return (
    <div className={styles.preparing} role="status">
      <span className={styles.spinner} aria-hidden="true" />
      {label}
    </div>
  )
}

export function CloseButton({ onClick, label }: { onClick: () => void; label: string }) {
  return (
    <button className={styles.close} onClick={onClick} aria-label={label}>
      <X size={18} />
    </button>
  )
}
