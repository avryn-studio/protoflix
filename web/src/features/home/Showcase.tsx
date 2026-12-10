import { cardFrame, onCardKeys, pointerOnly } from '../../lib/cardKeys'
import { Check, Info, Play, Plus } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import { Shelf } from '../../components/Shelf'
import { IconButton } from '../../design/primitives/IconButton'
import { playerPath, titlePath } from '../../lib/routes'
import { markCardArt } from '../../lib/sharedArt'
import type { MediaSummary, TechBadge } from '../../data/types'
import { useMyList } from '../../lib/account'
import { mediaSrc } from '../../lib/media'
import { pointerVars } from '../../lib/motion'
import { t } from '../../i18n'
import styles from './Showcase.module.css'

const pointer = pointerVars<HTMLDivElement>()

/** Card badge → catalogue quality filter (only the qualities the catalogue filters on). */
const qualityFilter: Partial<Record<TechBadge, string>> = { '4K UHD': '4K UHD', HDR10: 'HDR', HLG: 'HDR', 'Dolby Vision': 'HDR' } // i18n-ignore: technical names

/**
 * Wide key-art cards with the title's own logo, closing the page on its
 * strongest images. Same grammar as the other cards: facts on the card,
 * actions and a short synopsis on hover.
 */
export function Showcase({ title, items }: { title: string; items: MediaSummary[] }) {
  const navigate = useNavigate()
  const myList = useMyList()
  if (items.length === 0) return null
  return (
    <Shelf title={title} columns={3} minItemWidth={320}>
      {items.map((item) => (
        <div key={item.id} className={styles.card} {...pointer}>
          <Link to={titlePath(item.id)} viewTransition className={styles.frame} {...cardFrame} onKeyDown={onCardKeys} onClick={(e) => markCardArt(e.currentTarget, item.id)} aria-label={item.year > 0 ? `${item.title}, ${item.year}` : item.title}>
            <span className={styles.media} data-shared-art>
              <Photo
                name={item.backdrop}
                kind="backdrop"
                // i18n-ignore: CSS
                sizes="(min-width: 1400px) 600px, 40vw"
                fallback={item.artwork}
                focusX={item.focusX}
                focusY={0.2}
                tint={item.tint}
                className={styles.art}
              />
            </span>
            <span className={styles.shade} />
            <span className={styles.light} />
          </Link>

          <div className={styles.badges}>
            {item.badges
              .filter((b) => qualityFilter[b])
              .map((b) => (
                <Link
                  key={b}
                  to={`/films?quality=${encodeURIComponent(qualityFilter[b]!)}`}
                  viewTransition
                  className={styles.badge}
                  {...pointerOnly}
                  aria-label={t.catalog.card.allIn(b)}
                >
                  {b}
                </Link>
              ))}
          </div>

          <div className={styles.info}>
            {item.logo ? (
              <img {...mediaSrc(item.logo, 'logo')} sizes="240px" alt="" className={styles.logo} decoding="async" />
            ) : (
              <span className={styles.fallbackTitle}>{item.title}</span>
            )}
            <p className={styles.meta}>
              {/* A title not identified yet has no genre or year: nothing is shown for them. */}
              {item.genres[0] && (
                <Link to={`/films?genre=${encodeURIComponent(item.genres[0])}`} viewTransition className={styles.facet} {...pointerOnly}>
                  {item.genres[0]}
                </Link>
              )}
              {item.year > 0 && (
                <Link to={`/films?year=${item.year}`} viewTransition className={styles.facet} {...pointerOnly}>
                  {item.year}
                </Link>
              )}
              <span className={styles.extent}>{item.extent}</span>
            </p>
            <div className={styles.more}>
              <div className={styles.moreInner}>
                <p className={styles.synopsis}>{item.synopsis}</p>
                <div className={styles.actions}>
                  <button className={styles.play} {...pointerOnly} onClick={() => navigate(playerPath(item.id))}>
                    <Play size={14} fill="currentColor" strokeWidth={0} aria-hidden="true" />
                    {item.resume ? t.catalog.card.resume : t.catalog.card.watch}
                  </button>
                  {/* i18n-ignore: prop values */}
                  <IconButton size="md" tooltip="topStart" label={t.catalog.card.moreInfo} {...pointerOnly} onClick={() => navigate(titlePath(item.id), { viewTransition: true })}>
                    <Info size={17} strokeWidth={1.9} aria-hidden="true" />
                  </IconButton>
                  <IconButton
                    size="md"
                    // i18n-ignore: prop value
                    tooltip="topStart"
                    label={myList.has(item.id) ? t.catalog.card.unlist : t.catalog.card.list}
                    aria-pressed={myList.has(item.id)}
                    {...pointerOnly}
                    onClick={() => myList.toggle(item.id)}
                  >
                    {myList.has(item.id) ? <Check size={18} strokeWidth={2.4} aria-hidden="true" /> : <Plus size={18} strokeWidth={2} aria-hidden="true" />}
                  </IconButton>
                </div>
              </div>
            </div>
          </div>
        </div>
      ))}
    </Shelf>
  )
}
