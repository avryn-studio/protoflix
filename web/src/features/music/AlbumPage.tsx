import { usePageTitle } from '../../lib/title'
import { Check, ListPlus, ListStart, Music, Pause, Play, Plus, Shuffle } from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useParams } from 'react-router-dom'
import { AlbumCover } from '../../components/AlbumCover'
import { Shelf } from '../../components/Shelf'
import { Button } from '../../design/primitives/Button'
import { EmptyState } from '../../design/primitives/EmptyState'
import { toast } from '../../design/primitives/toast'
import { IconButton } from '../../design/primitives/IconButton'
import { albumById, albums as demoAlbums } from '../../data/music'
import type { Album } from '../../data/music'
import { useResource } from '../../api/store'
import { useOnServer } from '../../lib/library'
import { musicAlbumResource, musicAlbumsResource, toAlbum } from '../../lib/music'
import { albumLength, fmtTrack, trackCount } from '../../lib/musicFormat'
import { useAmbient } from '../../lib/ambient'
import { usePlayer } from '../../lib/player'
import { t } from '../../i18n'
import styles from './Music.module.css'
import { artistHref, musicPointer } from './links'
import { AlbumCard, Equalizer } from './parts'
import { AddToPlaylist } from './playlistParts'
import own from './Playlists.module.css'
import { PageLoading } from '../../design/primitives/PageLoading'
import { NotFoundPage } from '../misc/NotFoundPage'

export function AlbumPage() {
  const onServer = useOnServer()
  return onServer ? <ServerAlbumPage /> : <DemoAlbumPage />
}

function NotFound() {
  return <NotFoundPage title={t.catalog.music.albumNotFound} text={t.catalog.music.gone} away={{ to: '/musique', label: t.catalog.music.backToMusic }} />
}

function ServerAlbumPage() {
  const { id = '' } = useParams()
  const detail = useResource(musicAlbumResource, id)
  const all = useResource(musicAlbumsResource).data
  const a = useMemo(() => (detail.data ? toAlbum(detail.data) : null), [detail.data])
  const others = useMemo(() => {
    if (!a) return { similar: false, list: [] as Album[] }
    const list = (all?.items ?? []).filter((x) => x.id !== a.id).map(toAlbum)
    const near = list.filter((x) => x.artistId === a.artistId || (a.genre && x.genre === a.genre))
    return near.length ? { similar: true, list: near.slice(0, 12) } : { similar: false, list: list.slice(0, 6) }
  }, [a, all])
  if (detail.status === 'error') return <NotFound />
  if (!a) return <div className={styles.page}><PageLoading shape="album" retitle /></div>
  if (a.tracks.length === 0) return <EmptyState icon={Music} title={a.title} text={t.catalog.music.playFailed} />
  return <AlbumView a={a} others={others.list} similar={others.similar} />
}

function DemoAlbumPage() {
  const { id = '' } = useParams()
  const a = albumById(id)
  if (!a) return <NotFound />
  const more = demoAlbums.filter((x) => x.id !== a.id && (x.genre === a.genre || x.artist === a.artist))
  return <AlbumView a={a} others={more.length ? more : demoAlbums.filter((x) => x.id !== a.id).slice(0, 6)} similar={more.length > 0} listable />
}

/** An album: its cover, what it is, its tracks (by disc when there are several), then albums near it. */
function AlbumView({ a, others, similar, listable }: { a: Album; others: Album[]; similar: boolean; listable?: boolean }) {
  const p = usePlayer()
  usePageTitle(a.title)
  // Keeping an album aside is the demo's: the server has no music favourites yet.
  const [listed, setListed] = useState(false)
  // What goes into a playlist: the whole album, or one track (a server's only).
  const [adding, setAdding] = useState<{ ids: string[]; what: string } | null>(null)
  const ids = a.tracks.filter((tr) => tr.id && tr.available !== false).map((tr) => tr.id!)
  useAmbient(a.palette[2])
  const current = p.album?.id === a.id
  const discs = new Set(a.tracks.map((tr) => tr.disc ?? 1)).size > 1

  return (
    <div className={styles.page} style={{ '--ambient': a.palette[2], '--accent': a.palette[2] } as CSSProperties} key={a.id}>
      <section className={styles.albumHead} aria-labelledby="album-title">
        <div className={styles.headCover} {...musicPointer}>
          <AlbumCover album={a} className={styles.spotArt} />
          <span className={styles.albumLight} />
        </div>
        <div className={styles.headBody}>
          <p className={styles.kicker}>
            {t.catalog.music.album}
            {/* i18n-ignore: technical name */}
            {a.hiRes && <span className={styles.hires}>Hi-Res</span>}
          </p>
          <h1 id="album-title" className={styles.albumName}>
            {a.title}
          </h1>
          <p className={styles.spotMeta}>
            <Link to={artistHref(a)} viewTransition className={styles.artistLink}>
              {a.artist}
            </Link>
            <span>{[a.year || '', a.genre, t.catalog.music.tracks(trackCount(a)), albumLength(a)].filter(Boolean).join(' · ')}</span>
          </p>
          {a.format && <p className={styles.format}>{a.format}</p>}
          <div className={styles.spotActions}>
            <Button
              size="lg"
              icon={current && p.playing ? <Pause size={20} fill="currentColor" strokeWidth={0} /> : <Play size={20} fill="currentColor" strokeWidth={0} />}
              onClick={() => (current ? p.toggle() : p.play(a))}
            >
              {current ? (p.playing ? t.catalog.music.pause : t.catalog.music.resume) : t.catalog.music.listen}
            </Button>
            <IconButton size="lg" label={t.catalog.music.shuffleLabel} onClick={() => p.play(a, Math.floor(Math.random() * a.tracks.length), { shuffle: true })}>
              <Shuffle size={18} aria-hidden="true" />
            </IconButton>
            {!listable && ids.length > 0 && (
              <IconButton size="lg" label={t.catalog.music.lists.addAlbum(a.title)} onClick={() => setAdding({ ids, what: a.title })}>
                <ListPlus size={20} aria-hidden="true" />
              </IconButton>
            )}
            {listable && (
              <IconButton size="lg" label={listed ? t.catalog.music.unlist : t.catalog.music.list} aria-pressed={listed} onClick={() => setListed((l) => !l)}>
                {listed ? <Check size={20} aria-hidden="true" /> : <Plus size={20} aria-hidden="true" />}
              </IconButton>
            )}
          </div>
          {current && p.failed && <p className={styles.failed}>{t.catalog.music.playFailed}</p>}
        </div>
      </section>

      <ol className={styles.tracklist} aria-label={t.catalog.music.trackList}>
        {a.tracks.map((tr, i) => {
          const on = current && p.index === i
          const missing = tr.available === false
          const newDisc = discs && (i === 0 || (a.tracks[i - 1].disc ?? 1) !== (tr.disc ?? 1))
          return (
            <Fragment key={tr.id ?? tr.n}>
              {newDisc && <li className={styles.disc}>{t.catalog.music.disc(tr.disc ?? 1)}</li>}
              <li style={{ '--i': Math.min(i, 12) } as CSSProperties} className={tr.id ? own.line : undefined}>
                <button className={styles.trackRow} data-on={on || undefined} disabled={missing} onClick={() => (on ? p.toggle() : p.play(a, i))}>
                  <span className={styles.trackN}>
                    {on ? <Equalizer paused={!p.playing} /> : <span className={styles.trackNum}>{tr.n || i + 1}</span>}
                    <span className={styles.trackPlay} aria-hidden="true">
                      {on && p.playing ? <Pause size={14} fill="currentColor" strokeWidth={0} /> : <Play size={14} fill="currentColor" strokeWidth={0} />}
                    </span>
                  </span>
                  <span className={styles.trackMain}>
                    <span className={styles.trackTitle}>{tr.title}</span>
                    <span className={styles.trackArtist}>{missing ? t.catalog.music.missing : (tr.artist ?? a.artist)}</span>
                  </span>
                  <span className={`${styles.trackTime} tabular`}>{fmtTrack(tr.duration)}</span>
                </button>
                {tr.id && !missing && (
                  <span className={own.addOne}>
                    {p.queue && (
                      // « Lire ensuite » on the server's queue (ADR 0057, lot 3): right after the song playing.
                      <IconButton
                        size="sm"
                        label={t.player.queue.playNext(tr.title)}
                        tooltip="none" // i18n-ignore: tooltip side
                        onClick={() =>
                          void p.queueAdd('next', [{ track_id: tr.id! }]).then(
                            () => toast(t.player.queue.queued(tr.title)),
                            () => toast(t.catalog.music.playFailed),
                          )
                        }
                      >
                        <ListStart size={16} aria-hidden="true" />
                      </IconButton>
                    )}
                    {/* i18n-ignore: tooltip side */}
                    <IconButton size="sm" label={t.catalog.music.lists.addTrack(tr.title)} tooltip="none" onClick={() => setAdding({ ids: [tr.id!], what: tr.title })}>
                      <ListPlus size={16} aria-hidden="true" />
                    </IconButton>
                  </span>
                )}
              </li>
            </Fragment>
          )
        })}
      </ol>

      {adding && <AddToPlaylist trackIds={adding.ids} what={adding.what} onClose={() => setAdding(null)} />}

      {others.length > 0 && (
        <div className={styles.sections}>
          <Shelf title={similar ? t.catalog.music.similar : t.catalog.music.otherAlbums} columns={6} minItemWidth={170}>
            {others.map((x, i) => (
              <AlbumCard key={x.id} album={x} order={i} />
            ))}
          </Shelf>
        </div>
      )}
    </div>
  )
}
