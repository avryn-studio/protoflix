import { cardFrame, onCardKeys, pointerOnly } from '../lib/cardKeys'
import { Check, Link2, Play, Plus, Unplug } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import type { ArtworkSpec } from '../data/types'
import { playerPath, titlePath } from '../lib/routes'
import { useMyList } from '../lib/account'
import { markCardArt } from '../lib/sharedArt'
import { t } from '../i18n'
import { Photo } from './Photo'
import { IconButton } from '../design/primitives/IconButton'
import styles from './PosterCard.module.css'

export type PosterItem = {
  id: string
  title: string
  year: number
  genre: string
  runtime: string
  poster?: string
  badge?: string
  /** The poster's dominant colour (server): the ground it loads on. */
  tint?: string
  artwork: ArtworkSpec
  /** Where its genre, year and quality links lead: the films or the series. */
  kind?: 'movie' | 'series'
  /** Shared by this linked server (ADR 0050). */
  shared?: string
  /** That server does not answer: the poster is greyed until it does. */
  offline?: boolean
  /** A word at the foot of the poster: what a person did on it (a person's page). */
  note?: string
}

/**
 * Posters only, at rest: the art is the label. On hover (or focus) a peek
 * rises with the title, links into the catalogue by genre and year, and
 * the actions, each with its tooltip.
 */
/** Badge on the card → the catalogue's quality filter value. */
const qualityFilter: Record<string, string> = { '4K': '4K UHD', HDR: 'HDR', 'Dolby Vision': 'HDR', HDR10: 'HDR', HLG: 'HDR' } // i18n-ignore: technical names

export function PosterCard({ item, sizes }: { item: PosterItem; sizes: string }) {
  const navigate = useNavigate()
  const myList = useMyList()
  const listed = myList.has(item.id)
  const browse = item.kind === 'series' ? '/series' : '/films'
  return (
    <div className={styles.card} data-offline={item.offline || undefined}>
      <Link to={titlePath(item.id)} viewTransition className={styles.frame} {...cardFrame} onKeyDown={onCardKeys} onClick={(e) => markCardArt(e.currentTarget, item.id)} aria-label={[item.title, item.note, item.genre, item.year > 0 ? item.year : '', item.offline && item.shared && t.account.links.card.offline(item.shared)].filter(Boolean).join(', ')}>
        <span className={styles.media} data-shared-art>
          <Photo name={item.poster} kind="poster" sizes={sizes} fallback={item.artwork} tint={item.tint} className={styles.art} />
        </span>
        {/* No poster yet (no metadata provider): the title written on the drawn art. */}
        {!item.poster && (
          <span className={styles.untitled} aria-hidden="true">
            <b>{item.title}</b>
            {item.year > 0 && <small>{item.year}</small>}
          </span>
        )}
      </Link>
      {item.badge && (
        <Link
          to={`${browse}?quality=${encodeURIComponent(qualityFilter[item.badge] ?? item.badge)}`}
          viewTransition
          className={styles.badge}
          {...pointerOnly}
          aria-label={t.catalog.card.allIn(item.badge)}
        >
          {item.badge}
        </Link>
      )}
      {item.shared && (
        <span className={styles.shared} title={item.offline ? t.account.links.card.offline(item.shared) : t.account.links.card.sharedBy(item.shared)}>
          {item.offline ? <Unplug size={12} aria-hidden="true" /> : <Link2 size={12} aria-hidden="true" />}
          <span>{item.shared}</span>
        </span>
      )}
      {item.note && <span className={styles.note}>{item.note}</span>}
      <div className={styles.peek}>
        <p className={styles.title}>{item.title}</p>
        <p className={styles.meta}>
          {item.genre && (
            <Link to={`${browse}?genre=${encodeURIComponent(item.genre)}`} viewTransition className={styles.facet} {...pointerOnly}>
              {item.genre}
            </Link>
          )}
          {item.year > 0 && (
            <Link to={`${browse}?year=${item.year}`} viewTransition className={styles.facet} {...pointerOnly}>
              {item.year}
            </Link>
          )}
          <span className={styles.runtime}>{item.runtime}</span>
        </p>
        <div className={styles.actions}>
          {/* i18n-ignore: prop values */}
          <IconButton size="md" variant="tone" tooltip="topStart" label={t.catalog.card.play} {...pointerOnly} onClick={() => navigate(playerPath(item.id))}>
            <Play size={15} fill="currentColor" strokeWidth={0} aria-hidden="true" style={{ marginLeft: 2 }} />
          </IconButton>
          <IconButton
            size="md"
            // i18n-ignore: prop value
            tooltip="topStart"
            label={listed ? t.catalog.card.unlist : t.catalog.card.list}
            aria-pressed={listed}
            {...pointerOnly}
            onClick={() => myList.toggle(item.id)}
          >
            {listed ? <Check size={17} strokeWidth={2.4} aria-hidden="true" /> : <Plus size={17} strokeWidth={2} aria-hidden="true" />}
          </IconButton>
        </div>
      </div>
    </div>
  )
}
