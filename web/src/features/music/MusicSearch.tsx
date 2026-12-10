import { Search, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { useResource } from '../../api/store'
import { Shelf } from '../../components/Shelf'
import { api } from '../../lib/api'
import { artistName, musicSearchResource, toAlbum } from '../../lib/music'
import type { ApiAlbumDetail, MusicSearch as Found } from '../../lib/music'
import { usePlayer } from '../../lib/player'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import base from './Music.module.css'
import { AlbumCard } from './parts'
import { YtResults } from './youtube/YouTubeView'
import yt from './youtube/YouTube.module.css'
import styles from './MusicSearch.module.css'

/** The search box of the music page. Typing rests 450 ms before it searches. */
export function MusicSearchBox({ onQuery }: { onQuery: (q: string) => void }) {
  const [text, setText] = useState('')
  const ts = t.catalog.music.search
  useEffect(() => {
    const id = window.setTimeout(() => onQuery(text.trim()), 450)
    return () => window.clearTimeout(id)
  }, [text, onQuery])
  return (
    <form
      className={yt.search}
      role="search"
      onSubmit={(e) => {
        e.preventDefault()
        onQuery(text.trim())
      }}
    >
      <Search size={18} aria-hidden="true" className={yt.searchIcon} />
      <input
        className={yt.searchInput}
        type="search"
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={ts.hint}
        aria-label={ts.label}
        maxLength={200}
      />
      {text && (
        <button
          type="button"
          className={yt.searchClear}
          aria-label={ts.clear}
          onClick={() => {
            setText('')
            onQuery('')
          }}
        >
          <X size={16} aria-hidden="true" />
        </button>
      )}
    </form>
  )
}

const clock = (ms: number) => {
  const s = Math.round(ms / 1000)
  return s ? `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}` : ''
}

/** A song of the library: played within its album, from where it is. */
function SongRow({ s, order }: { s: Found['tracks'][number]; order: number }) {
  const p = usePlayer()
  const [busy, setBusy] = useState(false)
  const play = async () => {
    setBusy(true)
    try {
      const detail = await api<ApiAlbumDetail>(`/api/v1/music/albums/${encodeURIComponent(s.album_id)}`)
      const album = toAlbum(detail)
      const i = album.tracks.findIndex((x) => x.id === s.id)
      p.play(album, Math.max(0, i))
    } catch {
      toast(t.catalog.music.playFailed)
    } finally {
      setBusy(false)
    }
  }
  return (
    <li className={yt.row} style={{ '--i': order } as CSSProperties}>
      <span className={yt.rowArt}>{s.cover_url && <img src={s.cover_url} alt="" loading="lazy" />}</span>
      <button className={`${yt.rowText} ${styles.song}`} onClick={play} disabled={busy || !s.available} aria-label={t.catalog.music.search.playTrack(s.title, s.album_title)}>
        <span className={yt.rowTitle}>{s.title}</span>
        <span className={yt.rowSub}>{[s.artist, s.album_title].filter(Boolean).join(' · ')}</span>
      </button>
      <span className={yt.rowTime}>{clock(s.duration_ms)}</span>
    </li>
  )
}

/** What the library holds for q, then what YouTube Music finds when the tab is offered. */
export function MusicSearchResults({ q, youtube }: { q: string; youtube: boolean }) {
  const r = useResource(musicSearchResource, q)
  const ts = t.catalog.music.search
  const found = r.data
  const empty = found && found.artists.length + found.albums.length + found.tracks.length === 0
  return (
    <div className={base.sections}>
      {r.status === 'error' && <p className={yt.note}>{ts.failed}</p>}
      {!found && r.status !== 'error' && (
        <p className={yt.note} aria-live="polite">
          {ts.searching}
        </p>
      )}
      {empty && <p className={yt.note}>{ts.none(q)}</p>}
      {found && found.artists.length > 0 && (
        <section aria-labelledby="ms-artists">
          <h2 id="ms-artists" className={base.h2}>
            {ts.artists}
          </h2>
          <div className={base.chips}>
            {found.artists.map((a) => (
              <Link key={a.id} className={`${base.chip} ${styles.chipLink}`} to={`/musique?artiste=${encodeURIComponent(a.id)}#albums` /* i18n-ignore: route */}>
                {artistName(a)}
              </Link>
            ))}
          </div>
        </section>
      )}
      {found && found.albums.length > 0 && (
        <Shelf title={ts.albums} columns={6} minItemWidth={170}>
          {found.albums.map((a, i) => (
            <AlbumCard key={a.id} album={toAlbum(a)} order={i} />
          ))}
        </Shelf>
      )}
      {found && found.tracks.length > 0 && (
        <section aria-labelledby="ms-tracks">
          <h2 id="ms-tracks" className={base.h2}>
            {ts.tracks}
          </h2>
          <ul className={yt.list}>
            {found.tracks.map((s, i) => (
              <SongRow key={s.id} s={s} order={i} />
            ))}
          </ul>
        </section>
      )}
      {youtube && (
        <section aria-labelledby="ms-youtube">
          <h2 id="ms-youtube" className={base.h2}>
            {ts.youtube}
          </h2>
          <YtResults q={q} />
        </section>
      )}
    </div>
  )
}
