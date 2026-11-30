import { useEffect, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { useRail } from '../../lib/rail'
import { Logo } from './Logo'
import styles from './TopBar.module.css'

/**
 * Brand only: every control lives in the side rail.
 * - Viewer: the wordmark folds away once the page scrolls.
 * - Management: only the play mark shows; it unfolds the rail (and the
 *   wordmark) on click.
 */
export function TopBar() {
  const [scrolled, setScrolled] = useState(false)
  const admin = useLocation().pathname.startsWith('/admin')
  const { expanded, setExpanded } = useRail()

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 24)
    onScroll()
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [])

  const folded = admin ? !expanded : scrolled

  return (
    <header className={styles.bar} data-admin={admin || undefined} data-scrolled={scrolled || undefined}>
      {admin ? (
        <Logo collapsed={folded} expanded={expanded} onToggle={() => setExpanded((e) => !e)} />
      ) : (
        <Logo collapsed={folded} />
      )}
    </header>
  )
}
