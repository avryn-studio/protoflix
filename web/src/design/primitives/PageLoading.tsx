import { useEffect, useState } from 'react'
import { t } from '../../i18n'
import { usePageTitle } from '../../lib/title'
import { Skeleton } from './Skeleton'
import styles from './PageLoading.module.css'

/**
 * A page while what it shows is read: nothing for a quick answer (no
 * flash), then its shape in outline where the content will come.
 * - hero: a big title, its line and its buttons at the foot of a tall band (home, a title);
 * - album: a square cover with its title, then rows (an album, a playlist);
 * - list: a title, then rows (a space, a list);
 * - grid: a title, then rows of covers (music);
 * - spinner: a turning ring in the middle (the player).
 * A page whose title comes from its data says « Chargement… » in the tab
 * rather than the former page's name (`retitle`). The widths are in the
 * stylesheet: a title's bar is longer than its line.
 */
export function PageLoading({ shape, retitle = false, delay = 350 }: { shape: 'hero' | 'album' | 'list' | 'grid' | 'spinner'; retitle?: boolean; delay?: number }) {
  usePageTitle(retitle ? t.common.loading : null)
  const [shown, setShown] = useState(delay === 0)
  useEffect(() => {
    if (delay === 0) return
    const timer = window.setTimeout(() => setShown(true), delay)
    return () => window.clearTimeout(timer)
  }, [delay])
  return (
    <div className={styles.loading} data-shape={shape} aria-busy="true" aria-label={t.common.loading}>
      {shown && <Shape shape={shape} />}
    </div>
  )
}

function Shape({ shape }: { shape: 'hero' | 'album' | 'list' | 'grid' | 'spinner' }) {
  if (shape === 'spinner') return <span className={styles.spinner} aria-hidden="true" />
  if (shape === 'hero') {
    return (
      <>
        <Skeleton height={64} />
        <Skeleton />
        <span className={styles.actions}>
          <Skeleton height={52} width={168} />
          <Skeleton height={52} width={150} />
        </span>
      </>
    )
  }
  if (shape === 'list') {
    return (
      <>
        <Skeleton height={40} />
        <Skeleton />
        <span className={styles.rows}>
          <Skeleton height={44} count={6} />
        </span>
      </>
    )
  }
  if (shape === 'album') {
    return (
      <>
        <span className={styles.head}>
          <span className={styles.cover}>
            <Skeleton />
          </span>
          <span className={styles.lines}>
            <Skeleton height={40} />
            <Skeleton />
          </span>
        </span>
        <span className={styles.rows}>
          <Skeleton height={44} count={6} />
        </span>
      </>
    )
  }
  return (
    <>
      <Skeleton height={40} />
      <span className={styles.grid}>
        <Skeleton shape="poster" count={8} />
      </span>
    </>
  )
}
