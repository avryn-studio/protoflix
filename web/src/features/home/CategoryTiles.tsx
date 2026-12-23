import { Clapperboard, Music, Radio, Tv } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { AlbumCover } from '../../components/AlbumCover'
import { categories } from '../../data/mock'
import { albums } from '../../data/music'
import type { Album } from '../../data/music'
import { channels } from '../../data/tv'
import { mediaSrc } from '../../lib/media'
import { pointerVars } from '../../lib/motion'
import { t } from '../../i18n'
import styles from './CategoryTiles.module.css'

type TileId = 'films' | 'series' | 'tv' | 'music'

const icons: Record<TileId, LucideIcon> = {
  films: Clapperboard,
  series: Tv,
  tv: Radio,
  music: Music,
}

/** The library's own artwork, fanned out on the tile's right edge. */
type Tile = {
  id: TileId
  to: string
  label: string
  count: string
  posters?: readonly string[]
  stills?: readonly string[]
  albums?: readonly Album[]
  channels?: boolean
  /** A real server's first channels, by their logos. */
  logos?: readonly { id: string; logo: string }[]
}

function Plate({ category }: { category: Tile }) {
  if (category.posters) {
    return (
      <span className={`${styles.plate} ${styles.fan}`} aria-hidden="true">
        {category.posters.map((name, i) => (
          <img
            key={name}
            {...mediaSrc(name, 'poster')}
            sizes="80px"
            alt=""
            loading="lazy"
            decoding="async"
            className={styles.poster}
            style={{ '--n': i } as CSSProperties}
          />
        ))}
      </span>
    )
  }
  if (category.stills) {
    return (
      <span className={`${styles.plate} ${styles.stack}`} aria-hidden="true">
        {category.stills.map((name, i) => (
          <img
            key={name}
            {...mediaSrc(name, 'still')}
            sizes="140px"
            alt=""
            loading="lazy"
            decoding="async"
            className={styles.still}
            style={{ '--n': i } as CSSProperties}
          />
        ))}
      </span>
    )
  }
  if (category.albums) {
    return (
      <span className={`${styles.plate} ${styles.fan}`} aria-hidden="true">
        {category.albums.map((a, i) => (
          <span key={a.id} className={`${styles.poster} ${styles.square}`} style={{ '--n': i } as CSSProperties}>
            <AlbumCover album={a} bare className={styles.squareArt} />
          </span>
        ))}
      </span>
    )
  }
  // Live TV on a server: its own first channels, their logos on cards.
  if (category.logos?.length) {
    return (
      <span className={`${styles.plate} ${styles.stack}`} aria-hidden="true">
        {category.logos.map((c, n) => (
          <span key={c.id} className={`${styles.still} ${styles.blank} ${styles.logoCard}`} style={{ '--n': n } as CSSProperties}>
            <img src={c.logo} alt="" loading="lazy" decoding="async" />
          </span>
        ))}
      </span>
    )
  }
  // Live TV: channel cards fanned out, the glyph on the front one.
  const Icon = icons[category.id]
  return (
    <span className={`${styles.plate} ${styles.stack}`} aria-hidden="true">
      {channels.slice(0, 3).map((c, n) => (
        <span key={c.id} className={`${styles.still} ${styles.blank}`} style={{ '--n': n, '--ch': c.color } as CSSProperties}>
          {n === 0 ? <Icon size={30} strokeWidth={1.5} /> : <b className={styles.chShort}>{c.short}</b>}
        </span>
      ))}
    </span>
  )
}

const pointer = pointerVars<HTMLAnchorElement>()

/** On a real server: its counts and its own artwork. */
export type LiveTiles = { films: number; series: number; posters: string[]; stills: string[]; tv: boolean; logos?: { id: string; logo: string }[]; music?: { total: number; albums: Album[] } }

export function CategoryTiles({ live }: { live?: LiveTiles }) {
  // On a server, the tiles are its own: its counts, its artwork, no demo figure.
  const list: readonly Tile[] = live
    ? [
        // An empty kind has no tile: « 0 série » leads nowhere.
        ...(live.films ? [{ id: 'films' as const, to: '/films', label: '', count: t.catalog.home.films(live.films), posters: live.posters.slice(0, 3) }] : []),
        ...(live.series ? [{ id: 'series' as const, to: '/series', label: '', count: t.catalog.home.series(live.series), stills: live.stills.slice(0, 3) }] : []),
        ...(live.tv ? [{ id: 'tv' as const, to: '/tv', label: '', count: t.catalog.home.liveChannels, channels: true, logos: live.logos }] : []),
        ...(live.music?.total ? [{ id: 'music' as const, to: '/musique', label: '', count: t.catalog.music.albums(live.music.total), albums: live.music.albums }] : []),
      ]
    : categories.map((c) => ({ ...c, albums: 'albums' in c && c.albums ? albums.slice(0, 3) : undefined }))
  return (
    <nav className={styles.grid} aria-label={t.catalog.home.categories}>
      {list.map((category, i) => (
        <Link
          key={category.id}
          to={category.to}
          viewTransition
          className={styles.tile}
          style={{ '--i': i } as CSSProperties}
          {...pointer}
        >
          <Plate category={category} />
          <span className={styles.text}>
            <span className={styles.label}>{t.catalog.home.category[category.id]}</span>
            <span className={styles.count}>{category.count}</span>
          </span>
        </Link>
      ))}
    </nav>
  )
}
