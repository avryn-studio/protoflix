import { useEffect, useRef } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { createPortal } from 'react-dom'
import styles from './Dialog.module.css'
import { LayerDepth, useFocusTrap } from './focusTrap'

/*
 * Every modal surface of the client (frontend.md §3.7, §3.9): a centred
 * dialog, or a panel from the side. What a page must not have to remember:
 * - focus moves in (to [data-autofocus], else the first control, else the
 *   dialog), stays in (Tab cycles), and returns where it was on close;
 * - Escape closes the topmost dialog only, never the one beneath;
 * - the page behind is inert (not focusable, not read) and does not scroll;
 * - a press on the backdrop closes, unless `dismissable` is false.
 */

type Props = {
  /** Accessible name, when no visible title is linked with `labelledBy`. */
  label?: string
  labelledBy?: string
  onClose: () => void
  children: ReactNode
  /** centre: a dialog; side: a panel from the right edge. */
  placement?: 'centre' | 'side'
  /** md: 560 px; wide: 1080 px centred, 880 px from the side. */
  size?: 'md' | 'wide'
  /** false while something must not be lost by a stray press (a form being filled). */
  dismissable?: boolean
  className?: string
  style?: CSSProperties
}

/** The app's root, made inert while a dialog is open (counted: dialogs nest). */
let inertCount = 0
function setBackground(on: boolean) {
  const root = document.getElementById('root')
  inertCount += on ? 1 : -1
  const lock = inertCount > 0
  if (root) root.inert = lock
  document.documentElement.style.overflow = lock ? 'hidden' : ''
}

export function Dialog({ label, labelledBy, onClose, children, placement = 'centre', size = 'md', dismissable = true, className, style }: Props) {
  const box = useRef<HTMLDivElement>(null)
  const close = useRef(onClose)
  useEffect(() => {
    close.current = onClose
  })
  // The page behind: not focusable, not read, not scrolled. Declared before the
  // trap: its cleanup runs first, so the page is live again when focus goes back.
  useEffect(() => {
    setBackground(true)
    return () => setBackground(false)
  }, [])
  const depth = useFocusTrap(box, onClose)

  return createPortal(
    <div
      className={styles.scrim}
      data-placement={placement}
      onMouseDown={(e) => {
        if (dismissable && e.target === e.currentTarget) close.current()
      }}
    >
      <div
        ref={box}
        role="dialog"
        aria-modal="true"
        aria-label={labelledBy ? undefined : label}
        aria-labelledby={labelledBy}
        tabIndex={-1}
        className={[styles.box, className].filter(Boolean).join(' ')}
        data-placement={placement}
        data-size={size}
        style={style}
      >
        <LayerDepth.Provider value={depth}>{children}</LayerDepth.Provider>
      </div>
    </div>,
    document.body,
  )
}
