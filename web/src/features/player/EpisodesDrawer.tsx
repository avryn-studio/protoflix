import { Check, Play } from 'lucide-react'
import { useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import { playerPath } from '../../lib/routes'
import type { TitleDetail } from '../../data/titles'
import { CloseButton } from './overlays'
import { useFocusTrap } from '../../design/primitives/focusTrap'
import type { Playing } from './playback'
import styles from './Player.module.css'
import { t as dict } from '../../i18n'

/** Every episode of the season, from inside the player: jump without leaving it. */
export function EpisodesDrawer({ t, now, onClose }: { t: TitleDetail; now: Playing; onClose: () => void }) {
  const seasons = t.seasons!
  const [season, setSeason] = useState(now.episode?.season ?? 1)
  const list = seasons.find((s) => s.n === season)!.episodes
  const box = useRef<HTMLElement>(null)
  useFocusTrap(box, onClose)
  const te = dict.player.episodes

  return (
    <aside ref={box} tabIndex={-1} role="dialog" className={styles.drawer} aria-label={te.title} onClick={(e) => e.stopPropagation()}>
      <header className={styles.drawerHead}>
        <h2 className={styles.drawerTitle}>{te.title}</h2>
        <CloseButton onClick={onClose} label={te.close} />
      </header>
      {seasons.length > 1 && (
        <div className={styles.seasonTabs} role="tablist" aria-label={te.seasons}>
          {seasons.map((s) => (
            <button key={s.n} role="tab" aria-selected={s.n === season} className={styles.seasonTab} onClick={() => setSeason(s.n)}>
              {te.season(s.n)}
            </button>
          ))}
        </div>
      )}
      <ol className={styles.epList} key={season}>
        {list.map((ep, i) => {
          const current = now.episode?.season === season && now.episode.ep.n === ep.n
          const watched = ep.progress === 1
          // Begun and not finished, as the title page says it: a bar of a few seconds is not seen.
          const begun = !current && ep.progress !== undefined && ep.progress < 1
          return (
            <li key={ep.n} style={{ '--i': Math.min(i, 10) } as CSSProperties}>
              <Link to={playerPath(t.id, season, ep.n)} replace className={styles.epItem} data-current={current || undefined}>
                <span className={styles.epThumb} style={{ '--fx': `${Math.round(ep.focusX * 100)}%` } as CSSProperties}>
                  <span className={styles.epZoom}>
                    <Photo name={ep.still ?? t.backdrop} kind={ep.still ? 'still' : (t.backdropKind ?? 'backdrop')} sizes="160px" fallback={t.artwork} focusX={ep.focusX} focusY={0.3} className={styles.fillAbs} />
                  </span>
                  <span className={styles.epPlay} aria-hidden="true">
                    <Play size={16} fill="currentColor" strokeWidth={0} />
                  </span>
                  {ep.progress !== undefined && ep.progress < 1 && (
                    <span className={styles.epBar}>
                      <span style={{ transform: `scaleX(${ep.progress})` }} />
                    </span>
                  )}
                </span>
                <span className={styles.epText}>
                  <span className={styles.epTitle}>
                    {ep.n}. {ep.title}
                  </span>
                  <span className={styles.epMeta}>
                    {current ? <b className={styles.epNow}>{te.current}</b> : watched ? (
                      <span className={styles.epSeen}>
                        <Check size={12} strokeWidth={3} aria-hidden="true" /> {te.watched}
                      </span>
                    ) : begun ? (
                      <span className={styles.epBegun}>{te.begun}</span>
                    ) : null}
                    {ep.runtime}
                  </span>
                </span>
              </Link>
            </li>
          )
        })}
      </ol>
    </aside>
  )
}
