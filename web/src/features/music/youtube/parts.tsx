import { Check, Pause, Play, Plus } from 'lucide-react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { usePlayer } from '../../../lib/player'
import { trackIndex, useGetState, ytPath } from '../../../lib/ytmusic'
import { usePlayYt } from './play'
import type { YtItem } from '../../../lib/ytmusic'
import { t } from '../../../i18n'
import base from '../Music.module.css'
import { Equalizer } from '../parts'
import styles from './YouTube.module.css'

const accents = ['#d66bc4', '#6f8fd8', '#3fb6b0', '#d9a441', '#c4472f', '#8a7bd8', '#5fae6e', '#e07b54']
const accentOf = (id: string) => {
  let h = 0
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) | 0
  return accents[Math.abs(h) % accents.length]
}

/** The player's state for a song of YouTube: playing, arriving, or nothing. */
function useNow(it: YtItem) {
  const p = usePlayer()
  const got = useGetState(it.link)
  // The server's queue names the song by its video; otherwise, the library album it became.
  const current =
    (it.kind === 'track' && !!p.queue?.current?.video_id && p.queue.current.video_id === it.id) ||
    (!!p.album && !!got?.albumId && p.album.id === got.albumId && (it.kind !== 'track' || trackIndex(p.album, it.title) === p.index))
  return {
    p,
    got,
    playing: current && p.playing,
    current,
    coming: got?.state === 'asking' || got?.state === 'coming',
  }
}

/** The round button: play, pause, or a ring filling while the song arrives. */
export function PlayDisc({ it, list, playlist, className, size = 18 }: { it: YtItem; list?: YtItem[]; playlist?: string; className?: string; size?: number }) {
  const play = usePlayYt()
  const { p, got, playing, current, coming } = useNow(it)
  const ty = t.catalog.music.youtube
  return (
    <button
      className={`${styles.disc} ${className ?? ''}`}
      data-coming={coming || undefined}
      style={{ '--progress': got?.progress ?? 0 } as CSSProperties}
      aria-label={coming ? ty.getting(it.title) : ty.play(it.title)}
      aria-busy={coming || undefined}
      onClick={() => (current ? p.toggle() : !coming && void play(it, { list, playlist }))}
    >
      {coming ? (
        <span className={styles.ring} aria-hidden="true" />
      ) : playing ? (
        <Pause size={size} fill="currentColor" strokeWidth={0} aria-hidden="true" />
      ) : (
        <Play size={size} fill="currentColor" strokeWidth={0} aria-hidden="true" style={{ marginLeft: 2 }} />
      )}
    </button>
  )
}

/** Adds to the library without playing; « Added » once there. */
export function AddButton({ it, label }: { it: YtItem; label?: string }) {
  const play = usePlayYt()
  const got = useGetState(it.link)
  const ty = t.catalog.music.youtube
  const done = got?.state === 'ready' && !got.passing
  const coming = !got?.passing && (got?.state === 'asking' || got?.state === 'coming')
  return (
    <button className={styles.add} disabled={done || coming} data-done={done || undefined} onClick={() => void play(it, { add: true })}>
      {done ? <Check size={15} aria-hidden="true" /> : <Plus size={15} aria-hidden="true" />}
      {done ? ty.added : coming ? ty.gettingShort : (label ?? ty.add)}
    </button>
  )
}

function Picture({ it, round }: { it: YtItem; round?: boolean }) {
  return it.image ? (
    <img className={`${round ? base.artistArt : base.albumArt} ${styles.cover}`} src={it.image} alt="" loading="lazy" referrerPolicy="no-referrer" />
  ) : (
    <span className={styles.blank} aria-hidden="true" />
  )
}

/** A song, an album or a playlist as a square card; an artist as a disc. */
export function YtCard({ it, list, order = 0 }: { it: YtItem; list?: YtItem[]; order?: number }) {
  const { current, playing } = useNow(it)
  if (it.kind === 'artist') {
    return (
      <Link to={ytPath(it.id)} viewTransition className={base.artist} style={{ '--i': order } as CSSProperties}>
        <span className={base.artistDisc}>
          <Picture it={it} round />
        </span>
        <span className={base.artistName}>{it.title}</span>
        {it.subtitle && <span className={base.artistGenre}>{it.subtitle}</span>}
      </Link>
    )
  }
  const page = it.kind !== 'track'
  const cover = <Picture it={it} />
  return (
    <div className={base.albumCard} data-current={current || undefined} style={{ '--i': order, '--accent': accentOf(it.id) } as CSSProperties}>
      <div className={base.coverWrap}>
        {page ? (
          <Link to={ytPath(it.id)} viewTransition className={base.albumFrame} aria-label={it.title}>
            {cover}
            <span className={base.albumLight} />
          </Link>
        ) : (
          <span className={base.albumFrame}>
            {cover}
            <span className={base.albumLight} />
          </span>
        )}
        {it.link && it.kind !== 'playlist' && <PlayDisc it={it} list={list} className={base.coverPlay} />}
      </div>
      <div className={base.albumText}>
        {page ? (
          <Link to={ytPath(it.id)} viewTransition className={base.albumTitle} tabIndex={-1}>
            {it.title}
          </Link>
        ) : (
          <span className={base.albumTitle}>
            {current && <Equalizer paused={!playing} />}
            {it.title}
          </span>
        )}
        {it.subtitle && <span className={base.albumArtist}>{it.subtitle}</span>}
      </div>
    </div>
  )
}

const clock = (s?: number) => (s ? `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}` : '')

/** A song as a row: its picture, title and artist, its length, play and add. */
export function TrackRow({ it, list, playlist, n, order = 0 }: { it: YtItem; list?: YtItem[]; playlist?: string; n?: number; order?: number }) {
  const { current, playing } = useNow(it)
  return (
    <li className={styles.row} data-current={current || undefined} style={{ '--i': order } as CSSProperties}>
      <span className={styles.rowArt}>
        {n !== undefined && !it.image ? <span className={styles.rowN}>{current ? <Equalizer paused={!playing} /> : n}</span> : <Picture it={it} />}
        <PlayDisc it={it} list={list} playlist={playlist} className={styles.rowPlay} size={14} />
      </span>
      <span className={styles.rowText}>
        <span className={styles.rowTitle}>
          {current && it.image && <Equalizer paused={!playing} />}
          {it.title}
        </span>
        <span className={styles.rowSub}>{[it.artist || it.subtitle, it.album].filter(Boolean).join(' · ')}</span>
      </span>
      <span className={styles.rowTime}>{clock(it.seconds)}</span>
      <AddButton it={it} />
    </li>
  )
}
