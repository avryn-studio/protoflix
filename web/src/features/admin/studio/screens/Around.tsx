import { Play } from 'lucide-react'
import { t } from '../../../../i18n'
import styles from './Designer.module.css'

/*
 * What surrounds a screen where it shows, in grey: the rows of the home around
 * a row, the site's bar above a page, the work's page around its section or its
 * button, the picture above a line of the player. The screen is read in its
 * place, not alone in a box.
 */

const posters = (n: number, wide?: boolean) =>
  Array.from({ length: n }, (_, i) => <span key={i} className={styles.ghostPoster} data-wide={wide || undefined} />)

function Row({ label }: { label: string }) {
  return (
    <div className={styles.ghostRow}>
      <span className={styles.ghostLabel}>{label}</span>
      <div className={styles.ghostPosters}>{posters(6)}</div>
    </div>
  )
}

function Hero() {
  return (
    <div className={styles.ghostHero}>
      <span className={styles.ghostPoster} data-big />
      <div className={styles.ghostLines}>
        <span data-w="60" />
        <span data-w="35" />
        <span data-w="80" />
      </div>
    </div>
  )
}

export function Around({ placement, side }: { placement?: string; side: 'before' | 'after' }) {
  const tw = t.server.studio.designer
  switch (placement) {
    case 'home':
      return <Row label={side === 'before' ? tw.around.resume : tw.around.recent} />
    case 'nav':
      return side === 'before' ? (
        <div className={styles.ghostBar}>
          <span className={styles.ghostDot} />
          <span data-w="12" />
          <span data-w="10" />
          <span data-w="14" />
        </div>
      ) : null
    case 'title':
      return side === 'before' ? <Hero /> : <Row label={tw.around.similar} />
    // i18n-ignore: a placement
    case 'title.action':
      return side === 'before' ? (
        <>
          <Hero />
          <div className={styles.ghostButtons}>
            <span className={styles.ghostPlay}>
              <Play size={14} aria-hidden="true" />
              {tw.around.play}
            </span>
            <span className={styles.ghostPill} />
          </div>
        </>
      ) : null
    case 'player':
      return side === 'before' ? (
        <div className={styles.ghostVideo}>
          <span className={styles.ghostProgress} />
        </div>
      ) : null
  }
  return null
}
