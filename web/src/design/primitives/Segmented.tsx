import { useRef } from 'react'
import type { KeyboardEvent, ReactNode } from 'react'
import { useSlidingIndicator } from '../../lib/motion'
import styles from './Segmented.module.css'

export type SegmentOption<T extends string> = {
  id: T
  label: string
  count?: number | string
  /** Count shown in red. */
  alert?: boolean
  /** Small colour key before the label (e.g. a playback mode). */
  swatch?: string
  /** An icon before the label. */
  icon?: ReactNode
  /** The label's language when it is not the page's: a language's own name (« Français »), read with its accent. */
  lang?: string
}

/**
 * One value among a few, with a pill that slides to it (frontend.md §3.7).
 * A radio group: Tab enters on the chosen option, the arrows (and Home/End)
 * move and choose, as the WAI-ARIA pattern says.
 */
export function Segmented<T extends string>({ options, value, onChange, label }: { options: SegmentOption<T>[]; value: T; onChange: (v: T) => void; label: string }) {
  const root = useRef<HTMLDivElement>(null)
  const pill = useSlidingIndicator(root, '[aria-checked="true"]', value)

  const onKey = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    const last = options.length - 1
    const to =
      e.key === 'ArrowRight' || e.key === 'ArrowDown'
        ? i === last ? 0 : i + 1
        : e.key === 'ArrowLeft' || e.key === 'ArrowUp'
          ? i === 0 ? last : i - 1
          : e.key === 'Home'
            ? 0
            : e.key === 'End'
              ? last
              : -1
    if (to < 0) return
    e.preventDefault()
    onChange(options[to].id)
    root.current?.querySelectorAll<HTMLButtonElement>('[role="radio"]')[to]?.focus()
  }

  return (
    <div className={styles.segmented} role="radiogroup" aria-label={label} ref={root}>
      <span className={styles.pill} style={pill} aria-hidden="true" />
      {options.map((o, i) => {
        const on = o.id === value
        return (
          <button
            key={o.id}
            type="button"
            role="radio"
            aria-checked={on}
            lang={o.lang}
            tabIndex={on ? 0 : -1}
            className={styles.option}
            onClick={() => onChange(o.id)}
            onKeyDown={(e) => onKey(e, i)}
          >
            {o.swatch && <span className={styles.dot} style={{ background: o.swatch }} aria-hidden="true" />}
            {o.icon && (
              <span className={styles.icon} aria-hidden="true">
                {o.icon}
              </span>
            )}
            {o.label}
            {o.count !== undefined && (
              <span className={styles.count} data-alert={o.alert || undefined}>
                {o.count}
              </span>
            )}
          </button>
        )
      })}
    </div>
  )
}
