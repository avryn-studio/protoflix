import { useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { createPortal } from 'react-dom'
import styles from './Floating.module.css'

/*
 * A layer above the editor, placed next to a box (a pin, a card) or at a point
 * (a right-click), and kept inside the window: it flips to the other side when
 * there is no room. Tooltips, sheets and menus all use it.
 */

export type Anchor = { x: number; y: number; w?: number; h?: number }

type Props = {
  anchor: Anchor
  /** Where to open first: beside the box (right, then left) or below it. */
  side?: 'right' | 'below' | 'above'
  gap?: number
  kind?: 'tip' | 'sheet' | 'menu'
  className?: string
  children: ReactNode
  /** Mouse events pass through a tooltip; a sheet or a menu takes them. */
  interactive?: boolean
  onPointerEnter?: () => void
  onPointerLeave?: () => void
  role?: string
  id?: string
  label?: string
}

const MARGIN = 8

export function Floating({ anchor, side = 'right', gap = 10, kind = 'tip', className, children, interactive, onPointerEnter, onPointerLeave, role, id, label }: Props) {
  const box = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState<{ left: number; top: number; origin: string } | null>(null)

  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const w = el.offsetWidth
    const h = el.offsetHeight
    const vw = window.innerWidth
    const vh = window.innerHeight
    const aw = anchor.w ?? 0
    const ah = anchor.h ?? 0
    let left: number
    let top: number
    let origin: string
    if (side === 'right') {
      left = anchor.x + aw + gap
      origin = 'left'
      if (left + w > vw - MARGIN) {
        left = anchor.x - gap - w
        origin = 'right'
      }
      // Beside a box: centred on it. At a point (a right-click): from the point down, or up when there is no room.
      top = ah ? anchor.y + ah / 2 - h / 2 : anchor.y + h > vh - MARGIN ? anchor.y - h : anchor.y
    } else {
      left = anchor.x + aw / 2 - w / 2
      origin = 'center'
      top = side === 'above' ? anchor.y - gap - h : anchor.y + ah + gap
      if (side === 'below' && top + h > vh - MARGIN) top = anchor.y - gap - h
      if (side === 'above' && top < MARGIN) top = anchor.y + ah + gap
    }
    left = Math.min(Math.max(MARGIN, left), vw - w - MARGIN)
    top = Math.min(Math.max(MARGIN, top), vh - h - MARGIN)
    setPlace({ left, top, origin })
  }, [anchor.x, anchor.y, anchor.w, anchor.h, side, gap])

  const style: CSSProperties = place ? { left: place.left, top: place.top, transformOrigin: place.origin } : { left: -9999, top: -9999, opacity: 0 }
  return createPortal(
    <div
      ref={box}
      className={[styles.floating, styles[kind], className].filter(Boolean).join(' ')}
      /* i18n-ignore: CSS values */
      style={style}
      data-interactive={interactive || undefined}
      data-shown={place ? true : undefined}
      onPointerEnter={onPointerEnter}
      onPointerLeave={onPointerLeave}
      role={role}
      id={id}
      aria-label={label}
    >
      {children}
    </div>,
    document.body,
  )
}
