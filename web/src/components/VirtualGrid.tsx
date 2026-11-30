import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'

/*
 * A grid that only mounts the rows near the screen, once it holds more than
 * `threshold` cards (frontend.md §3.10): a library of 5 000 films scrolls
 * like one of 50. Below the threshold it is a plain list, cascade included.
 *
 * The columns follow the CSS of `className` (repeat(auto-fill, minmax(…)));
 * `minItemWidth` and the gaps must match it. Row height is measured on the
 * first card shown, so the cards keep their own proportions.
 */
type Props<T> = {
  items: T[]
  keyOf: (item: T) => string
  renderItem: (item: T, index: number) => ReactNode
  className: string
  minItemWidth: number
  gapX: number
  gapY: number
  /** Card height ÷ width, for the first estimate before a card is measured. */
  ratio: number
  threshold?: number
  /** Rows mounted above and below the screen. */
  overscan?: number
  label?: string
  /** The class and style of each cell (<li>), by index in the whole list. */
  cellClass?: string
  cellStyle?: (index: number) => CSSProperties | undefined
}

export function VirtualGrid<T>({ items, keyOf, renderItem, className, minItemWidth, gapX, gapY, ratio, threshold = 300, overscan = 4, label, cellClass, cellStyle }: Props<T>) {
  const list = useRef<HTMLUListElement>(null)
  const [width, setWidth] = useState(0)
  const [cardH, setCardH] = useState(0)
  const [view, setView] = useState({ top: 0, height: typeof window === 'undefined' ? 1000 : window.innerHeight })
  const virtual = items.length > threshold

  useLayoutEffect(() => {
    const el = list.current
    if (!el || !virtual) return
    const ro = new ResizeObserver(() => setWidth(el.clientWidth))
    ro.observe(el)
    setWidth(el.clientWidth)
    return () => ro.disconnect()
  }, [virtual])

  // Where the grid stands against the window, on scroll and resize (one update per frame).
  useEffect(() => {
    if (!virtual) return
    const raf = { id: 0 }
    const measure = () => {
      raf.id = 0
      const el = list.current
      if (el) setView({ top: el.getBoundingClientRect().top, height: window.innerHeight })
    }
    const onScroll = () => {
      if (!raf.id) raf.id = requestAnimationFrame(measure)
    }
    measure()
    window.addEventListener('scroll', onScroll, { passive: true })
    window.addEventListener('resize', onScroll)
    return () => {
      cancelAnimationFrame(raf.id)
      window.removeEventListener('scroll', onScroll)
      window.removeEventListener('resize', onScroll)
    }
  }, [virtual])

  if (!virtual) {
    return (
      <ul className={className} aria-label={label}>
        {items.map((it, i) => (
          <li key={keyOf(it)} className={cellClass} style={cellStyle?.(i)}>
            {renderItem(it, i)}
          </li>
        ))}
      </ul>
    )
  }

  const cols = Math.max(1, Math.floor((width + gapX) / (minItemWidth + gapX)))
  const cellW = width > 0 ? (width - gapX * (cols - 1)) / cols : minItemWidth
  const rowH = (cardH || cellW * ratio) + gapY
  const rows = Math.ceil(items.length / cols)
  const first = Math.max(0, Math.floor(-view.top / rowH) - overscan)
  const last = Math.min(rows, Math.ceil((view.height - view.top) / rowH) + overscan)
  const shown = items.slice(first * cols, last * cols)

  return (
    <ul
      ref={list}
      className={className}
      aria-label={label}
      style={{ paddingTop: first * rowH, paddingBottom: Math.max(0, (rows - last) * rowH) } as CSSProperties}
    >
      {shown.map((it, i) => (
        <li
          key={keyOf(it)}
          className={cellClass}
          style={cellStyle?.(first * cols + i)}
          ref={i === 0 ? (el) => void (el && el.offsetHeight > 0 && el.offsetHeight !== cardH && setCardH(el.offsetHeight)) : undefined}
        >
          {renderItem(it, first * cols + i)}
        </li>
      ))}
    </ul>
  )
}
