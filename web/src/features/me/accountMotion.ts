import { useLayoutEffect, useRef } from 'react'
import { prefersReducedMotion } from '../../lib/motion'

/*
 * The account page's two movements measured in script. Both start from what is on screen
 * at that moment, so a second change takes over from the first instead of waiting for it.
 */

const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)' // i18n-ignore: --ease-cine, for the Web Animations API

/** Off without the API (tests) or when the system asks for less motion. */
const still = (el: Element) => typeof el.animate !== 'function' || prefersReducedMotion()

/** The vertical shift an unfinished move still gives an element. */
const shiftOf = (el: Element) => {
  const m = getComputedStyle(el).transform
  return m && m !== 'none' ? new DOMMatrix(m).m42 : 0
}

/** A list whose rows slide to their new place when it is reordered, grows or shrinks. Each row carries `data-row`. */
export function useSlidingRows<T extends HTMLElement>() {
  const list = useRef<T>(null)
  const places = useRef(new Map<string, number>())
  const moves = useRef(new Map<string, Animation>())
  useLayoutEffect(() => {
    const before = places.current
    const now = new Map<string, number>()
    for (const el of list.current?.querySelectorAll<HTMLElement>('[data-row]') ?? []) {
      const id = el.dataset.row!
      now.set(id, el.offsetTop)
      const was = before.get(id)
      if (was === undefined || was === el.offsetTop || still(el)) continue
      const from = was + shiftOf(el) - el.offsetTop
      moves.current.get(id)?.cancel()
      moves.current.set(id, el.animate([{ transform: `translateY(${from}px)` }, { transform: 'none' }], { duration: 380, easing: EASE })) // i18n-ignore: CSS
    }
    places.current = now
  })
  return list
}

/** A box that follows the height of what it holds: a form that opens, a step that replaces another. */
export function useFollowHeight() {
  const outer = useRef<HTMLDivElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const box = outer.current
    const held = inner.current
    if (!box || !held || typeof ResizeObserver === 'undefined') return
    const size = { h: held.offsetHeight, w: held.offsetWidth }
    const move: { now?: Animation } = {}
    const ro = new ResizeObserver(() => {
      const h = held.offsetHeight
      const w = held.offsetWidth
      // A new width (a window being resized) reflows at once: only a change of content moves.
      if (h !== size.h && w === size.w && !still(box)) {
        const from = move.now?.playState === 'running' ? box.offsetHeight : size.h
        move.now?.cancel()
        // i18n-ignore: CSS
        move.now = box.animate([{ height: `${from}px`, overflow: 'clip' }, { height: `${h}px`, overflow: 'clip' }], { duration: 360, easing: EASE })
      }
      size.h = h
      size.w = w
    })
    ro.observe(held)
    return () => ro.disconnect()
  }, [])
  return { outer, inner }
}
