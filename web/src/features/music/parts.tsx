import { Pause, Play } from 'lucide-react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { AlbumCover } from '../../components/AlbumCover'
import type { Album } from '../../data/music'
import { usePlayer } from '../../lib/player'
import { t } from '../../i18n'
import { albumPath, musicPointer } from './links'
import styles from './Music.module.css'


/** Three bars that dance while a track plays, and rest when paused. */
export function Equalizer({ paused }: { paused?: boolean }) {
  return (
    <span className={styles.eq} data-paused={paused || undefined} aria-hidden="true">
      <span />
      <span />
      <span />
    </span>
  )
}

/** Square cover with title and artist under it; plays the album from the cover. */
export function AlbumCard({ album, order = 0 }: { album: Album; order?: number }) {
  const p = usePlayer()
  const current = p.album?.id === album.id
  return (
    <div
      className={styles.albumCard}
      data-current={current || undefined}
      style={{ '--i': order, '--accent': album.palette[2] } as CSSProperties}
    >
      <div className={styles.coverWrap}>
        <Link
          to={albumPath(album.id)}
          viewTransition
          className={styles.albumFrame}
          aria-label={`${album.title}, ${album.artist}`}
          {...musicPointer}
        >
          <AlbumCover album={album} className={styles.albumArt} />
          <span className={styles.albumLight} />
        </Link>
        <button
          className={styles.coverPlay}
          aria-label={current && p.playing ? t.catalog.music.pauseAlbum(album.title) : t.catalog.music.listenTo(album.title)}
          onClick={() => (current ? p.toggle() : p.play(album))}
        >
          {current && p.playing ? (
            <Pause size={18} fill="currentColor" strokeWidth={0} aria-hidden="true" />
          ) : (
            <Play size={18} fill="currentColor" strokeWidth={0} aria-hidden="true" style={{ marginLeft: 2 }} />
          )}
        </button>
      </div>
      <div className={styles.albumText}>
        <Link to={albumPath(album.id)} viewTransition className={styles.albumTitle} tabIndex={-1}>
          {current && <Equalizer paused={!p.playing} />}
          {album.title}
        </Link>
        <span className={styles.albumArtist}>
          {/* A year of 0 is an unknown year: not written. */}
          {[album.artist, album.year || ''].filter(Boolean).join(' · ')}
        </span>
      </div>
    </div>
  )
}
