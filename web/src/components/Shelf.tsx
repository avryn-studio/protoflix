import { ChevronLeft, ChevronRight, ArrowRight } from 'lucide-react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { IconButton } from '../design/primitives/IconButton'
import { t } from '../i18n'
import styles from './Shelf.module.css'

type Props = {
  title: string
  /** Optional "see all" destination. */
  to?: string
  /**
   * Columns visible at once. Items size from the row's own width, so the
   * last full column lands exactly on the page gutter.
   */
  columns: number
  /** Smallest item width before columns start to overflow into the scroll. */
  minItemWidth?: number
  children: ReactNode[]
}

/**
 * Horizontal row of cards: snap scrolling, soft edges, and floating
 * arrows that only appear when there is more to see in that direction.
 */
export function Shelf({ title, to, columns, minItemWidth = 140, children }: Props) {
  // i18n-ignore: CSS
  const itemWidth = `max(${minItemWidth}px, calc((100cqw - ${columns - 1} * var(--gap)) / ${columns}))`
  const id = useId()
  const track = useRef<HTMLUListElement>(null)
  const [edges, setEdges] = useState({ start: true, end: true })

  const measure = useCallback(() => {
    const el = track.current
    if (!el) return
    const max = el.scrollWidth - el.clientWidth
    setEdges({ start: el.scrollLeft <= 2, end: el.scrollLeft >= max - 2 })
  }, [])

  useEffect(() => {
    const el = track.current
    if (!el) return
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    el.addEventListener('scroll', measure, { passive: true })
    return () => {
      ro.disconnect()
      el.removeEventListener('scroll', measure)
    }
  }, [measure])

  const page = (dir: 1 | -1) => {
    const el = track.current
    if (!el) return
    el.scrollBy({ left: dir * el.clientWidth * 0.86, behavior: 'smooth' })
  }

  return (
    <section
      className={styles.shelf}
      aria-labelledby={id}
      style={{ '--item-w': itemWidth } as CSSProperties}
      data-start={edges.start || undefined}
      data-end={edges.end || undefined}
    >
      <header className={styles.head}>
        <h2 id={id} className={styles.title}>
          {title}
        </h2>
        {to && (
          <Link to={to} viewTransition className={styles.all}>
            {t.common.seeAll} <ArrowRight size={15} aria-hidden="true" />
          </Link>
        )}
      </header>

      <div className={styles.viewport}>
        <ul ref={track} className={styles.track}>
          {children.map((child, i) => (
            <li key={i} className={styles.item}>
              {child}
            </li>
          ))}
        </ul>
        <IconButton
          variant="floating"
          label={t.common.previous}
          // i18n-ignore: prop value
          tooltip="none"
          className={`${styles.nav} ${styles.prev}`}
          disabled={edges.start}
          onClick={() => page(-1)}
        >
          <ChevronLeft size={20} />
        </IconButton>
        <IconButton
          variant="floating"
          label={t.common.next}
          // i18n-ignore: prop value
          tooltip="none"
          className={`${styles.nav} ${styles.next}`}
          disabled={edges.end}
          onClick={() => page(1)}
        >
          <ChevronRight size={20} />
        </IconButton>
      </div>
    </section>
  )
}
