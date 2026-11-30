import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, PointerEvent as RPointerEvent, RefObject } from 'react'

export function prefersReducedMotion() {
  // i18n-ignore: media query
  return typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

export function useReducedMotion() {
  const [reduce, setReduce] = useState(prefersReducedMotion)
  useEffect(() => {
    // i18n-ignore: media query
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
    const on = () => setReduce(mq.matches)
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [])
  return reduce
}

/**
 * Writes the pointer position into CSS custom properties on the element:
 * --mx / --my in px (for spotlights) and --px / --py normalised to -1..1
 * (for parallax). Throttled to one write per frame.
 */
export function pointerVars<T extends HTMLElement>() {
  let frame = 0
  return {
    onPointerMove(e: RPointerEvent<T>) {
      const el = e.currentTarget
      const { clientX, clientY } = e
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => {
        const r = el.getBoundingClientRect()
        const x = clientX - r.left
        const y = clientY - r.top
        el.style.setProperty('--mx', `${x}px`)
        el.style.setProperty('--my', `${y}px`)
        el.style.setProperty('--px', ((x / r.width) * 2 - 1).toFixed(3))
        el.style.setProperty('--py', ((y / r.height) * 2 - 1).toFixed(3))
      })
    },
    onPointerLeave(e: RPointerEvent<T>) {
      cancelAnimationFrame(frame)
      const el = e.currentTarget
      el.style.setProperty('--px', '0')
      el.style.setProperty('--py', '0')
    },
  }
}

/**
 * Positions a single indicator element over the active child of a container,
 * so selection moves between items instead of blinking from one to the next.
 */
export function useSlidingIndicator(
  container: RefObject<HTMLElement | null>,
  activeSelector: string,
  /** Change this when the active item changes (e.g. the pathname). */
  activeKey: string,
): CSSProperties {
  const [style, setStyle] = useState<CSSProperties>({ opacity: 0 })
  const first = useRef(true)

  useLayoutEffect(() => {
    const root = container.current
    if (!root) return
    const measure = () => {
      const active = root.querySelector<HTMLElement>(activeSelector)
      if (!active) {
        setStyle((s) => ({ ...s, opacity: 0 }))
        return
      }
      const r = root.getBoundingClientRect()
      const a = active.getBoundingClientRect()
      setStyle({
        opacity: 1,
        width: a.width,
        height: a.height,
        // i18n-ignore: CSS
        transform: `translate(${a.left - r.left}px, ${a.top - r.top}px)`,
        transition: first.current ? 'none' : undefined,
      })
      first.current = false
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(root)
    return () => ro.disconnect()
  }, [container, activeSelector, activeKey])

  return style
}

/**
 * Counts up to `target` with an exponential ease-out: from 0 on first
 * appearance, then from the last shown value when the target changes.
 */
export function useCountUp(target: number, duration = 900) {
  const [value, setValue] = useState(0)
  const shown = useRef(0)
  const reduce = useReducedMotion()

  useEffect(() => {
    if (reduce) return
    const start = performance.now()
    const origin = shown.current
    const span = shown.current === 0 ? duration : Math.min(duration, 600)
    const handle = { raf: 0 }
    const tick = (now: number) => {
      const t = Math.min(1, (now - start) / span)
      const v = t === 1 ? target : origin + (target - origin) * (1 - Math.pow(2, -10 * t))
      shown.current = v
      setValue(v)
      if (t < 1) handle.raf = requestAnimationFrame(tick)
    }
    handle.raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(handle.raf)
  }, [target, duration, reduce])

  return reduce ? target : value
}

/** Re-renders every `ms` while the document is visible. */
export function useTicker(ms: number) {
  const [tick, setTick] = useState(0)
  useEffect(() => {
    let id = 0
    const start = () => {
      window.clearInterval(id)
      id = window.setInterval(() => setTick((t) => t + 1), ms)
    }
    const onVis = () => (document.hidden ? window.clearInterval(id) : start())
    start()
    document.addEventListener('visibilitychange', onVis)
    return () => {
      window.clearInterval(id)
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [ms])
  return tick
}
