import { Copy } from 'lucide-react'
import { useLayoutEffect, useRef } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { useCountUp } from '../../lib/motion'
import type { JobState, PlaybackMode, SessionState, SourceState } from '../../data/types'
import { jobStateMeta, playModeMeta, sessionStateMeta, sourceStateMeta, type Tone } from './status'
import styles from './ui.module.css'
import { toast } from '../../design/primitives/toast'
import { Button } from '../../design/primitives/Button'
import { getLocale, t } from '../../i18n'

/* ---------- Layout primitives ---------- */

export function PageHeader({
  title,
  description,
  actions,
}: {
  title: string
  description?: string
  actions?: ReactNode
}) {
  return (
    <header className={styles.pageHeader}>
      <div>
        <h1 className={styles.pageTitle}>{title}</h1>
        {description && <p className={styles.pageDesc}>{description}</p>}
      </div>
      {actions && <div className={styles.pageActions}>{actions}</div>}
    </header>
  )
}

export function Panel({
  title,
  aside,
  children,
  className,
  flush,
  order = 0,
}: {
  title?: ReactNode
  aside?: ReactNode
  children: ReactNode
  className?: string
  flush?: boolean
  /** Position in the page, used to stagger the entrance. */
  order?: number
}) {
  return (
    <section className={`${styles.panel} ${className ?? ''}`} style={{ '--i': order } as CSSProperties}>
      {(title || aside) && (
        <header className={styles.panelHeader}>
          {title && <h2 className={styles.panelTitle}>{title}</h2>}
          {aside}
        </header>
      )}
      <div className={flush ? undefined : styles.panelBody}>{children}</div>
    </section>
  )
}

/* ---------- Status vocabulary ---------- */

export function Pill({
  tone,
  children,
  dot,
  live,
}: {
  tone: Tone
  children: ReactNode
  dot?: boolean
  /** Pulsing dot: something is happening right now. */
  live?: boolean
}) {
  return (
    <span className={`${styles.pill} ${styles[tone]}`}>
      {(dot || live) && <span className={`${styles.pillDot} ${live ? styles.live : ''}`} aria-hidden="true" />}
      {children}
    </span>
  )
}

export function ModePill({ mode, videoKept }: { mode: PlaybackMode; videoKept?: boolean | null }) {
  const m = playModeMeta(mode, videoKept)
  return (
    <Pill tone={m.tone} dot>
      {m.label}
    </Pill>
  )
}

export function SessionStatePill({ state }: { state: SessionState }) {
  const m = sessionStateMeta(state)
  return (
    <Pill tone={m.tone} live={state === 'playing'}>
      {m.label}
    </Pill>
  )
}

export function JobStatePill({ state }: { state: JobState }) {
  const m = jobStateMeta(state)
  return (
    <Pill tone={m.tone} dot live={state === 'running'}>
      {m.label}
    </Pill>
  )
}

export function SourceStatePill({ state }: { state: SourceState }) {
  const m = sourceStateMeta(state)
  return (
    <Pill tone={m.tone} dot>
      {m.label}
    </Pill>
  )
}

/* ---------- Data display ---------- */

export function Stat({
  label,
  value,
  unit,
  foot,
}: {
  label: string
  value: ReactNode
  unit?: string
  foot?: ReactNode
}) {
  return (
    <div className={styles.stat}>
      <p className={styles.statLabel}>{label}</p>
      <p className={styles.statValue}>
        {value}
        {unit && <span className={styles.statUnit}>{unit}</span>}
      </p>
      {foot && <div className={styles.statFoot}>{foot}</div>}
    </div>
  )
}

/** `label` names what is measured, for a screen reader: a meter without one is announced as a bare number. */
export function Meter({ value, tone, label }: { value: number; tone?: 'auto' | Tone; label?: string }) {
  const pct = Math.round(Math.max(0, Math.min(1, value)) * 100)
  const tn = tone && tone !== 'auto' ? tone : pct >= 90 ? 'danger' : pct >= 75 ? 'warning' : 'info'
  return (
    <div className={styles.meter} role="meter" aria-label={label} aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
      <div className={`${styles.meterFill} ${styles[`bg_${tn}`]}`} style={{ transform: `scaleX(${pct / 100})` }} />
    </div>
  )
}

/** A number that counts up when it first appears, then follows live updates. */
export function CountUp({ value, decimals = 0 }: { value: number; decimals?: number }) {
  const v = useCountUp(value)
  return (
    <span className="tabular">
      {v.toLocaleString(getLocale(), { minimumFractionDigits: decimals, maximumFractionDigits: decimals })}
    </span>
  )
}

/** Moved to the design system (frontend.md §3.7); re-exported for the pages that import it from here. */
export { Segmented } from '../../design/primitives/Segmented'
export type { SegmentOption } from '../../design/primitives/Segmented'

/** Copies a path (or any text) to the clipboard and says so: long paths are cut on screen. */
export function CopyButton({ text, label = t.server.ui.copyPath }: { text: string; label?: string }) {
  const copy = () =>
    navigator.clipboard.writeText(text).then(
      () => toast(t.server.ui.pathCopied),
      () => toast(t.server.ui.copyRefused),
    )
  return (
    <button type="button" className={styles.copy} onClick={copy} aria-label={t.server.ui.copyLabel(label, text)} title={label}>
      <Copy size={14} aria-hidden="true" />
    </button>
  )
}

/**
 * The two answers of a question asked in place (a full scan, removing a
 * source): focus goes to « Annuler », the safe answer, so Enter never
 * confirms by accident; Escape cancels; either way focus goes back to
 * the control that asked (`back`), not to the page.
 */
export function ConfirmActions({
  confirm,
  onConfirm,
  onCancel,
  back,
  className,
}: {
  confirm: string
  onConfirm: () => void
  onCancel: () => void
  back?: () => HTMLElement | null | undefined
  className?: string
}) {
  // Focus goes back once the question has closed (its unmount after an answer; not React's
  // trial unmount in development, which would move focus before anyone answered).
  const backRef = useRef(back)
  const answered = useRef(false)
  useLayoutEffect(() => {
    backRef.current = back
  })
  useLayoutEffect(
    () => () => {
      if (answered.current) backRef.current?.()?.focus()
    },
    [],
  )
  const cancel = () => {
    answered.current = true
    onCancel()
  }
  return (
    <span
      className={className}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return
        e.stopPropagation()
        cancel()
      }}
    >
      <Button
        size="sm"
        variant="subtle"
        onClick={() => {
          answered.current = true
          onConfirm()
        }}
      >
        {confirm}
      </Button>
      <Button size="sm" variant="ghost" autoFocus onClick={cancel}>
        {t.common.cancel}
      </Button>
    </span>
  )
}
