import { useCallback, useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import styles from './RailPopover.module.css'

type Props = {
  /** Accessible name of the trigger. */
  label: string
  /** Trigger class (the rail item look) and its content (icon, avatar…). */
  triggerClassName: string
  trigger: ReactNode
  /** Hover capsule shown on the trigger while the bubble is closed. */
  tip?: ReactNode
  /** Items at the foot of the rail open upwards. */
  anchor?: 'top' | 'bottom'
  width?: number
  dialogLabel: string
  children: (close: () => void) => ReactNode
}

/**
 * A bubble that pops out of a rail item, to its right. It folds back into
 * the item on close (faster than it opened), and closes on Escape, on a
 * press outside, and when the page changes.
 */
export function RailPopover({
  label,
  triggerClassName,
  trigger,
  tip,
  anchor = 'top',
  width = 380,
  dialogLabel,
  children,
}: Props) {
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const { pathname } = useLocation()
  const [openOn, setOpenOn] = useState<string | null>(null)
  const [closing, setClosing] = useState(false)
  const open = openOn === pathname

  const finish = useCallback(() => {
    setClosing(false)
    setOpenOn(null)
  }, [])

  const close = useCallback(() => {
    if (openOn === pathname) setClosing(true)
  }, [openOn, pathname])

  const show = useCallback(() => {
    setClosing(false)
    setOpenOn(pathname)
  }, [pathname])

  // Fallback in case animationend never fires (hidden tab, motion off).
  useEffect(() => {
    if (!closing) return
    const t = window.setTimeout(finish, 260)
    return () => window.clearTimeout(t)
  }, [closing, finish])

  useEffect(() => {
    if (!open) return
    const onDown = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) close()
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      // Closed from the keyboard inside the bubble: back to its button, not to the top of the page.
      if (root.current?.contains(document.activeElement)) button.current?.focus()
      close()
    }
    document.addEventListener('pointerdown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open, close])

  return (
    <div ref={root} className={styles.root} data-open={(open && !closing) || undefined}>
      <button
        ref={button}
        className={triggerClassName}
        aria-label={label}
        aria-expanded={open && !closing}
        aria-haspopup="dialog"
        onClick={() => (open && !closing ? close() : show())}
      >
        {trigger}
        {!(open && !closing) && tip}
      </button>
      {open && (
        <div
          role="dialog"
          aria-label={dialogLabel}
          className={styles.bubble}
          data-anchor={anchor}
          data-closing={closing || undefined}
          style={{ width }}
          onAnimationEnd={(e) => {
            if (closing && e.target === e.currentTarget) finish()
          }}
        >
          {children(close)}
        </div>
      )}
    </div>
  )
}
