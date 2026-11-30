import { Play, RotateCcw } from 'lucide-react'
import { Link } from 'react-router-dom'
import { playerPath, titlePath } from '../../lib/routes'
import { Photo } from '../../components/Photo'
import { Shelf } from '../../components/Shelf'
import type { ResumeEntry } from '../../data/types'
import { pointerVars } from '../../lib/motion'
import { formatLeft, t } from '../../i18n'
import styles from './ContinueWatching.module.css'

const pointer = pointerVars<HTMLDivElement>()

/**
 * Resume cards carry their own information: title and episode on the
 * still, time left in the corner. On hover the copy steps up and the
 * actions take its place, each with its tooltip.
 */
const fromStart = (path: string) => `${path}${path.includes('?') ? '&' : '?'}t=0`

export function ContinueWatching({ items }: { items: ResumeEntry[] }) {
  if (items.length === 0) return null

  return (
    <Shelf title={t.catalog.home.continue.title} columns={4} minItemWidth={260}>
      {items.map((item) => {
        const play = playerPath(item.mediaId, item.season, item.episode)
        const verb = item.upNext ? t.catalog.home.continue.play : t.catalog.home.continue.resume
        return (
          <div key={item.id} className={styles.card} data-next={item.upNext || undefined} {...pointer}>
            <Link
              to={play}
              className={styles.frame}
              aria-label={item.upNext ? t.catalog.home.continue.watchNext(item.title, item.subtitle) : t.catalog.home.continue.resumeLabel(item.title, item.subtitle, item.remainingMin)}
            >
              <span className={styles.media}>
                {/* i18n-ignore: CSS */}
                <Photo name={item.still} kind="still" sizes="(min-width: 1100px) 24vw, 48vw" fallback={item.artwork} className={styles.art} />
              </span>
              <span className={styles.shade} />
              <span className={styles.light} />
              {!item.upNext && (
                <span className={styles.track} aria-hidden="true">
                  <span className={styles.fill} style={{ transform: `scaleX(${item.progress})` }} />
                </span>
              )}
            </Link>

            <span className={styles.left} aria-hidden="true">
              {item.upNext ? t.catalog.home.continue.nextEpisode : formatLeft(item.remainingMin)}
            </span>

            <div className={styles.info}>
              <Link to={titlePath(item.mediaId)} viewTransition className={styles.title}>
                {item.title}
              </Link>
              <p className={styles.sub}>{item.subtitle}</p>
              <div className={styles.actionsWrap}>
                <div className={styles.actions}>
                  <Link to={play} className={styles.resume}>
                    <Play size={14} fill="currentColor" strokeWidth={0} aria-hidden="true" />
                    {verb}
                  </Link>
                  {!item.upNext && (
                    <Link to={fromStart(play)} className={styles.again} aria-label={t.catalog.home.continue.fromStart} title={t.catalog.home.continue.fromStart}>
                      <RotateCcw size={16} strokeWidth={2} aria-hidden="true" />
                    </Link>
                  )}
                </div>
              </div>
            </div>
          </div>
        )
      })}
    </Shelf>
  )
}
