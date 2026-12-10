import { useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import type { MediaSummary } from '../../data/types'
import { api } from '../../lib/api'
import { cardFrame, onCardKeys } from '../../lib/cardKeys'
import { mediaSrc } from '../../lib/media'
import { titlePath } from '../../lib/routes'
import { markCardArt } from '../../lib/sharedArt'
import { t } from '../../i18n'
import { planOf, usePlanPreview } from '../player/serverPlayback'
import styles from './Collection.module.css'
import { spanOf } from './collectionLayout'

/*
 * A small collection, composed: every title has a real place, its picture
 * framed on its subject (focus_x) and arriving on its own colour
 * (dominant_color), and each says how it will play in this browser before
 * the click: the server's forecast, the same as the title page's. A series
 * speaks for the episode it would start, the account's next one.
 */
export function Collection({ items }: { items: MediaSummary[] }) {
  if (items.length === 0) return null
  return (
    <section className={styles.section} aria-labelledby="collection-title">
      <header className={styles.head}>
        <h2 id="collection-title">{t.catalog.home.collection.title}</h2>
        <p>{t.catalog.home.collection.lead(items.length)}</p>
      </header>
      <ul className={styles.wall} data-few={items.length < 4 || undefined}>
        {items.map((item, i) => (
          // From four titles on, the first (the newest with a picture) leads: two columns, two rows.
          <Tile key={item.id} item={item} order={i} lead={i === 0 && items.length >= 4} span={spanOf(i, items.length)} />
        ))}
      </ul>
    </section>
  )
}

function Tile({ item, order, lead, span }: { item: MediaSummary; order: number; lead: boolean; span?: 'wide' | 'full' }) {
  const ref = useRef<HTMLLIElement>(null)
  // The forecast is asked for once the tile comes near the screen.
  const [near, setNear] = useState(() => typeof IntersectionObserver === 'undefined')
  useEffect(() => {
    const el = ref.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver((e) => e.some((x) => x.isIntersecting) && (setNear(true), io.disconnect()), { rootMargin: '200px' })
    io.observe(el)
    return () => io.disconnect()
  }, [])
  const label = item.year > 0 ? `${item.title}, ${item.year}` : item.title
  return (
    <li ref={ref} className={styles.tile} data-lead={lead || undefined} data-span={span} style={{ '--tint': item.tint, '--i': order } as CSSProperties}>
      <Link to={titlePath(item.id)} viewTransition className={styles.frame} {...cardFrame} onKeyDown={onCardKeys} onClick={(e) => markCardArt(e.currentTarget, item.id)} aria-label={label} aria-describedby={`fc-${item.id}`}>
        <span className={styles.media} data-shared-art>
          <Photo
            name={item.backdrop}
            kind="backdrop"
            // i18n-ignore: CSS
            sizes={lead ? '(min-width: 900px) 60vw, 100vw' : '(min-width: 900px) 30vw, 100vw'}
            fallback={item.artwork}
            focusX={item.focusX}
            focusY={0.3}
            tint={item.tint}
            eager={lead}
            className={styles.art}
          />
        </span>
        <span className={styles.shade} aria-hidden="true" />
        <span className={styles.info}>
          {item.logo ? <img {...mediaSrc(item.logo, 'logo')} sizes="280px" alt="" className={styles.logo} decoding="async" /> : <span className={styles.name}>{item.title}</span>}
          <span className={styles.meta}>{[item.year > 0 ? item.year : '', item.extent].filter(Boolean).join(' · ')}</span>
          <Forecast id={item.id} kind={item.kind} badges={item.badges} ask={near} />
        </span>
      </Link>
    </li>
  )
}

/** The episode a series would start for this account (the server's next_episode_id); null once all is seen. */
function useNextEpisode(seriesId: string | undefined) {
  const [next, setNext] = useState<{ of: string; id: string | null } | null>(null)
  useEffect(() => {
    if (!seriesId) return
    const run = { live: true }
    api<{ next_episode_id?: string | null }>(`/api/v1/items/${encodeURIComponent(seriesId)}`)
      .then((d) => run.live && setNext({ of: seriesId, id: d.next_episode_id ?? null }))
      .catch(() => run.live && setNext({ of: seriesId, id: null }))
    return () => {
      run.live = false
    }
  }, [seriesId])
  return next && next.of === seriesId ? next.id : null
}

/** How this title will play here: kept (green) or converted (amber), from the server's plan-preview. */
function Forecast({ id, kind, badges, ask }: { id: string; kind: MediaSummary['kind']; badges: string[]; ask: boolean }) {
  const series = kind === 'series'
  const episode = useNextEpisode(ask && series ? id : undefined)
  const preview = usePlanPreview(!ask ? undefined : series ? (episode ?? undefined) : kind === 'movie' ? id : undefined)
  const tf = t.title.fidelity
  if (!preview || preview.playable_now === false) return <span id={`fc-${id}`} hidden />
  const plan = planOf(preview)
  const kept = plan.video.kept
  const headline = plan.mode === 'direct_play' ? tf.direct : plan.mode === 'remux' ? tf.remux : kept ? tf.audio : tf.converted
  // A series' badges sum up all its episodes: the next one is said by its plan.
  const height = preview.output?.height
  const what = !kept ? plan.video.output : series ? (height ? `${height}p` : '') : badges.join(' · ')
  return (
    <span id={`fc-${id}`} className={styles.forecast} data-kept={kept || undefined}>
      <span className={styles.dot} aria-hidden="true" />
      {series && <span className={styles.what}>{t.catalog.home.collection.nextEpisode} </span>}
      <b>{headline}</b>
      {what && (
        <>
          {' '}
          <span className={styles.what}>{what}</span>
        </>
      )}
    </span>
  )
}
