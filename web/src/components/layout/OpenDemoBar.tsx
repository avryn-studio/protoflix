import { X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { t } from '../../i18n'
import { getLocale } from '../../i18n/locale'
import styles from './OpenDemoBar.module.css'

/*
 * The public demo's bar (VITE_DEMO=open, protoflix.club/essayer/): on every
 * page but the player, it says what this is, credits the films and leads back
 * to the site. Folded, it stays a small tab; the choice lasts the visit.
 */
const KEY = 'pf-open-demo-bar'

export function OpenDemoBar() {
  const { pathname } = useLocation()
  const [open, setOpen] = useState(() => sessionStorage.getItem(KEY) !== 'folded')
  const ref = useRef<HTMLElement>(null)
  const player = pathname.startsWith('/lecture')
  // What the bar covers, the page keeps clear: the keyboard's focus and the anchors stop above it (and above the tab bar under it).
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const root = document.documentElement
    // and the page's end can rise above it
    const fit = () => {
      const px = `${Math.max(0, innerHeight - el.getBoundingClientRect().top) + 8}px`
      root.style.scrollPaddingBottom = px
      document.body.style.paddingBottom = px
    }
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(el)
    addEventListener('resize', fit)
    // the browser scrolls only to what is wholly hidden: a control half under the bar is brought up too
    const pinned = (n: Element | null): boolean => !!n && (['fixed', 'sticky'].includes(getComputedStyle(n).position) || pinned(n.parentElement))
    const reveal = (e: FocusEvent) => {
      const f = e.target
      if (!(f instanceof Element) || !f.matches(':focus-visible') || pinned(f)) return
      requestAnimationFrame(() => {
        const over = f.getBoundingClientRect().bottom - el.getBoundingClientRect().top + 8
        if (over > 0) scrollBy({ top: over })
      })
    }
    addEventListener('focusin', reveal)
    return () => {
      ro.disconnect()
      removeEventListener('resize', fit)
      removeEventListener('focusin', reveal)
      root.style.scrollPaddingBottom = ''
      document.body.style.paddingBottom = ''
    }
  }, [open, player])
  if (player) return null
  const en = getLocale() === 'en'
  const fold = (o: boolean) => {
    sessionStorage.setItem(KEY, o ? 'open' : 'folded')
    setOpen(o)
  }
  const d = t.shell.openDemo
  if (!open)
    return (
      <button ref={(b) => void (ref.current = b)} type="button" className={styles.tab} onClick={() => fold(true)}>
        <span className={styles.dot} aria-hidden="true" />
        {d.show}
      </button>
    )
  return (
    <aside ref={ref} className={styles.bar} aria-label={d.label}>
      <span className={styles.label}>
        <span className={styles.dot} aria-hidden="true" />
        {d.label}
      </span>
      <p className={styles.text}>
        {d.what} <span className={styles.credit}>{d.credit}</span>
      </p>
      <span className={styles.links}>
        <a className={styles.primary} href={en ? '/en/install/' : '/installer/'}>
          {d.install}
        </a>
        <a className={styles.link} href={en ? '/en/' : '/'}>
          {d.site}
        </a>
        <button type="button" className={`${styles.link} ${styles.hide}`} onClick={() => fold(false)}>
          {d.hide}
        </button>
      </span>
      {/* on a phone, folding is a cross in the corner: the three actions would not hold on one line */}
      <button type="button" className={styles.close} onClick={() => fold(false)} aria-label={d.hide}>
        <X size={16} aria-hidden="true" />
      </button>
    </aside>
  )
}
