import { createContext, useContext, useEffect, useId, useRef } from 'react'
import type { RefObject } from 'react'

/*
 * What every layer over the page must do with the keyboard (frontend.md
 * §3.9), whether a modal Dialog or a panel inside the player:
 * - focus moves in (to [data-autofocus], else the first control, else the
 *   layer), unless a control took it itself (autoFocus);
 * - Tab cycles inside; Escape closes the topmost layer only;
 * - focus returns where it was when the layer goes.
 */

// i18n-ignore: CSS selector
const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

/*
 * Open layers, bottom to top. Ordered by nesting depth, not by mount order:
 * React mounts a child's effects before its parent's, so a layer opened
 * inside another in the same render would otherwise end up beneath it.
 */
const stack: { id: string; depth: number }[] = []
const isTop = (id: string) => stack[stack.length - 1]?.id === id

/** The nesting depth of layers, provided by each layer to what it contains. */
export const LayerDepth = createContext(0)

/** Returns the depth to provide to the layer's children. */
export function useFocusTrap(box: RefObject<HTMLElement | null>, onClose: () => void): number {
  const id = useId()
  const depth = useContext(LayerDepth) + 1
  const close = useRef(onClose)
  useEffect(() => {
    close.current = onClose
  })

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    const at = stack.findIndex((d) => d.depth > depth)
    stack.splice(at < 0 ? stack.length : at, 0, { id, depth })
    const el = box.current
    if (isTop(id) && !el?.contains(document.activeElement)) {
      const first = el?.querySelector<HTMLElement>('[data-autofocus]') ?? el?.querySelector<HTMLElement>(FOCUSABLE)
      ;(first ?? el)?.focus({ preventScroll: true })
    }

    const onKey = (e: KeyboardEvent) => {
      if (!isTop(id)) return
      if (e.key === 'Escape') {
        e.stopPropagation()
        close.current()
        return
      }
      if (e.key !== 'Tab' || !el) return
      const items = [...el.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((x) => x === document.activeElement || !x.checkVisibility || x.checkVisibility())
      if (items.length === 0) {
        e.preventDefault()
        el.focus()
        return
      }
      const i = items.indexOf(document.activeElement as HTMLElement)
      if (e.shiftKey && i <= 0) {
        e.preventDefault()
        items[items.length - 1].focus()
      } else if (!e.shiftKey && (i === items.length - 1 || i < 0)) {
        e.preventDefault()
        items[0].focus()
      }
    }
    window.addEventListener('keydown', onKey, true)
    return () => {
      window.removeEventListener('keydown', onKey, true)
      const i = stack.findIndex((d) => d.id === id)
      if (i >= 0) stack.splice(i, 1)
      // Back where the person was, if that place still exists.
      if (before && document.contains(before)) before.focus({ preventScroll: true })
    }
  }, [id, depth, box])

  return depth
}
