import { createElement, useState } from 'react'
import { Button } from '../../design/primitives/Button'
import { iconOf, toneLabel } from './icons'
import type { Action, Media, Meta, RowAction, Tone } from './types'
import styles from './Surfaces.module.css'

/* The small pieces the blocks share: pictures, bars, pairs, a row's actions. */

/** Runs an action; `done` is called once the module said yes (to empty a field). */
export type Run = (a: Action, values?: Record<string, unknown>, done?: () => void) => void

export function Thumb({ url, shape, className }: { url: string; shape?: 'poster' | 'wide' | 'square' | 'row'; className?: string }) {
  const [failed, setFailed] = useState(false)
  if (failed) return <span className={`${styles.thumb} ${className ?? ''}`} data-shape={shape} aria-hidden="true" />
  return <img className={`${styles.thumb} ${className ?? ''}`} data-shape={shape} src={url} alt="" loading="lazy" decoding="async" onError={() => setFailed(true)} />
}

/** A row's picture: the work's poster or backdrop when the module named one, else its own image. */
export function RowPicture({ media, url }: { media?: Media; url?: string }) {
  if (media)
    return (
      <span className={styles.rowMedia} data-shape={media.shape}>
        <Thumb url={media.image.url} shape={media.shape} />
      </span>
    )
  return url ? <Thumb url={url} shape="row" /> : null
}

export function Bar({ value, tone, label }: { value: number; tone?: Tone; label?: string }) {
  const pct = Math.round(Math.max(0, Math.min(1, value)) * 100)
  return (
    <span className={styles.barLine}>
      <span className={styles.bar} data-tone={toneLabel(tone)} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-valuetext={label}>
        <span style={{ width: `${pct}%` }} />
      </span>
      {label && <span className={`${styles.barLabel} tabular`}>{label}</span>}
    </span>
  )
}

/** Pairs: « Bibliothèque Films », « Débit 12,1 Mo/s ». */
export function MetaView({ meta }: { meta?: Meta }) {
  if (!meta?.length) return null
  return (
    <span className={styles.meta}>
      {meta.map((m, i) => (
        <span key={`${m.label}-${i}`} className={styles.metaItem}>
          {m.icon && createElement(iconOf(m.icon), { size: 12, 'aria-hidden': true })}
          <span className={styles.metaLabel}>{m.label}</span>
          <span className="tabular">{m.value}</span>
        </span>
      ))}
    </span>
  )
}

/** What can be done with a row, a card or the feature, each in the module's words. */
export function ActionButtons({ actions, run, busy, compact, className }: { actions?: RowAction[]; run: Run; busy: boolean; compact?: boolean; className?: string }) {
  if (!actions?.length) return null
  return (
    <span className={`${styles.rowActions} ${className ?? ''}`} data-compact={compact || undefined}>
      {actions.slice(0, 4).map((a, i) => {
        const danger = a.action.type === 'invoke' && a.action.destructive
        return (
          <Button
            key={`${a.label}-${i}`}
            variant={danger ? 'ghost' : 'secondary'}
            size="sm"
            icon={a.icon ? createElement(iconOf(a.icon), { size: 15 }) : undefined}
            className={styles.rowAction}
            data-danger={danger || undefined}
            data-icon-only={(compact && !!a.icon) || undefined}
            aria-label={compact && a.icon ? a.label : undefined}
            title={compact && a.icon ? a.label : undefined}
            disabled={busy && a.action.type === 'invoke'}
            onClick={() => run(a.action)}
          >
            {compact && a.icon ? null : a.label}
          </Button>
        )
      })}
    </span>
  )
}
