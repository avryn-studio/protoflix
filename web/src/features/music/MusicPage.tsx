import { ListPlus, Music, Pause, Play, Shuffle } from 'lucide-react'
import { useMemo, useState } from 'react'
import { DropZone } from '../downloads/DropZone'
import type { CSSProperties } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { AlbumCover } from '../../components/AlbumCover'
import { Shelf } from '../../components/Shelf'
import { Button } from '../../design/primitives/Button'
import { EmptyState } from '../../design/primitives/EmptyState'
import { albumById, albums as demoAlbums, artists as demoArtists, playlists, recentlyPlayed } from '../../data/music'
import type { Album } from '../../data/music'
import { useResource, useResourceIf } from '../../api/store'
import { downloadsResource } from '../../api/resources/downloads'
import { useOnServer } from '../../lib/library'
import { musicAlbumResource, musicAlbumsResource, musicArtistsResource, musicRecentResource, artistName, toAlbum } from '../../lib/music'
import { albumLength, trackCount } from '../../lib/musicFormat'
import { useAmbient } from '../../lib/ambient'
import { usePlayer } from '../../lib/player'
import { resumable } from '../../lib/musicQueue'
import { dailyMixesResource } from '../../lib/musicMixes'
import { useDeviceQueues } from '../../lib/useDeviceQueues'
import { toast } from '../../design/primitives/toast'
import { playlistsResource } from '../../lib/playlists'
import type { ApiPlaylist } from '../../lib/playlists'
import { useMe } from '../../lib/serverSession'
import { useActiveModules } from '../../lib/catalog'
import { YouTubeView } from './youtube/YouTubeView'
import { MusicSearchBox, MusicSearchResults } from './MusicSearch'
import yt from './youtube/YouTube.module.css'
import { compareText, formatRelative, t } from '../../i18n'
import styles from './Music.module.css'
import { albumPath, artistHref, musicPointer } from './links'
import { AlbumCard, Equalizer } from './parts'
import { CreatePlaylist, PlaylistCard as ServerPlaylistCard } from './playlistParts'
import own from './Playlists.module.css'
import { PageLoading } from '../../design/primitives/PageLoading'

/** An artist on the shelf: what the album filter matches, and the cover that shows them. */
type ArtistItem = { key: string; name: string; detail: string; cover: Album }

const random = (n: number) => Math.floor(Math.random() * Math.max(1, n))

function Spotlight({ a, kicker }: { a: Album; kicker: string }) {
  const p = usePlayer()
  const current = p.album?.id === a.id
  return (
    <section className={styles.spot} aria-labelledby="spot-title">
      <Link to={albumPath(a.id)} viewTransition className={styles.spotCover} {...musicPointer} aria-label={`${a.title}, ${a.artist}`}>
        <AlbumCover album={a} className={styles.spotArt} />
        <span className={styles.albumLight} />
      </Link>
      <div className={styles.spotBody}>
        <p className={styles.kicker}>
          {kicker}
          {/* i18n-ignore: technical name */}
          {a.hiRes && <span className={styles.hires}>Hi-Res</span>}
        </p>
        <h2 id="spot-title" className={styles.spotTitle}>
          {a.title}
        </h2>
        <p className={styles.spotMeta}>
          <Link to={artistHref(a)} className={styles.artistLink}>
            {a.artist}
          </Link>
          <span>{[a.year || '', a.genre, t.catalog.music.tracks(trackCount(a)), albumLength(a)].filter(Boolean).join(' · ')}</span>
        </p>
        <div className={styles.spotActions}>
          <Button
            size="lg"
            icon={current && p.playing ? <Pause size={20} fill="currentColor" strokeWidth={0} /> : <Play size={20} fill="currentColor" strokeWidth={0} />}
            onClick={() => (current ? p.toggle() : p.play(a))}
          >
            {current ? (p.playing ? t.catalog.music.pause : t.catalog.music.resume) : t.catalog.music.listen}
          </Button>
          <Button size="lg" variant="secondary" icon={<Shuffle size={18} />} onClick={() => p.play(a, random(trackCount(a)), { shuffle: true })}>
            {t.catalog.music.shuffle}
          </Button>
        </div>
        {a.tracks.length > 0 && (
          <ol className={styles.spotTracks}>
            {a.tracks.slice(0, 4).map((tr, i) => {
              const on = current && p.index === i
              return (
                <li key={tr.id ?? tr.n}>
                  <button className={styles.spotTrack} data-on={on || undefined} disabled={tr.available === false} onClick={() => p.play(a, i)}>
                    <span className={styles.spotN}>{on ? <Equalizer paused={!p.playing} /> : tr.n || i + 1}</span>
                    {tr.title}
                  </button>
                </li>
              )
            })}
          </ol>
        )}
      </div>
    </section>
  )
}

function PlaylistCard({ id, order }: { id: string; order: number }) {
  const pl = playlists.find((x) => x.id === id)!
  const p = usePlayer()
  const covers = pl.albums.map((x) => albumById(x)!)
  return (
    <button
      className={styles.playlist}
      style={{ '--i': order, '--accent': covers[0].palette[2] } as CSSProperties}
      onClick={() => p.play(covers[0])}
      {...musicPointer}
    >
      <span className={styles.mosaic} aria-hidden="true">
        {covers.map((c) => (
          <AlbumCover key={c.id} album={c} bare className={styles.mosaicArt} />
        ))}
      </span>
      <span className={styles.playlistText}>
        <span className={styles.playlistTitle}>{pl.title}</span>
        <span className={styles.playlistDetail}>{pl.detail}</span>
      </span>
      <span className={styles.playlistPlay} aria-hidden="true">
        <Play size={16} fill="currentColor" strokeWidth={0} />
      </span>
    </button>
  )
}

export function MusicPage() {
  const onServer = useOnServer()
  return onServer ? (
    // Albums dropped here go to a music library (ADR 0047).
    <DropZone kind="music">
      <ServerMusicPage />
    </DropZone>
  ) : (
    <DemoMusicPage />
  )
}

/** The server's music: albums, artists, this account's listening and its playlists. */
function ServerMusicPage() {
  const albums = useResource(musicAlbumsResource)
  const artists = useResource(musicArtistsResource).data
  const recent = useResource(musicRecentResource).data
  const lists = useResourceIf(!!albums.data?.items.length, playlistsResource).data
  const list = useMemo(() => (albums.data?.items ?? []).map(toAlbum), [albums.data])
  // The newest album leads, with its tracks.
  const lead = useResourceIf(list.length > 0, musicAlbumResource, list[0]?.id ?? '')
  const me = useMe()
  const youtube = useYouTubeTab()
  const downloads = useResourceIf(youtube, downloadsResource).data
  // What came from YouTube: the albums its finished downloads became, newest first.
  const fromYouTube = useMemo(() => {
    const byId = new Map(list.map((a) => [a.id, a]))
    const seen = new Set<string>()
    const out: Album[] = []
    for (const d of [...(downloads?.items ?? [])].sort((x, y) => (y.finished_at ?? '').localeCompare(x.finished_at ?? ''))) {
      const a = d.origin === 'youtube' && d.state === 'completed' && d.work?.item_id ? byId.get(d.work.item_id) : undefined
      if (a && !seen.has(a.id)) {
        seen.add(a.id)
        out.push(a)
      }
    }
    return out
  }, [downloads, list])

  if (albums.status === 'error') return <EmptyState icon={Music} title={t.catalog.music.title} text={t.catalog.music.loadFailed} />
  if (!albums.data) return <div className={styles.page}><PageLoading shape="grid" /></div>
  if (list.length === 0) {
    return (
      <div className={styles.page}>
        <EmptyState
          icon={Music}
          title={t.catalog.music.emptyTitle}
          text={t.catalog.music.emptyText}
          action={
            me?.role === 'admin' && (
              <Link to="/admin/bibliotheques" viewTransition className={styles.artistLink}>
                {t.catalog.music.emptyAdmin}
              </Link>
            )
          }
        />
      </div>
    )
  }

  const spot = lead.data && lead.data.id === list[0].id ? toAlbum(lead.data) : list[0]
  const covers = new Map(list.map((a) => [a.artistId, a]))
  const shelf: ArtistItem[] = (artists?.items ?? [])
    .filter((ar) => covers.has(ar.id))
    .map((ar) => ({ key: ar.id, name: artistName(ar), detail: t.catalog.music.albums(ar.album_count), cover: covers.get(ar.id)! }))
  const tracks = list.reduce((n, a) => n + trackCount(a), 0)
  return (
    <Library
      albums={list}
      artists={shelf}
      recent={(recent ?? []).map(toAlbum)}
      mixes
      spotlight={spot}
      kicker={t.catalog.music.added(formatRelative(albums.data.items[0].added_at))}
      summary={t.catalog.music.summary(albums.data.total, artists?.total ?? shelf.length, tracks)}
      artistKey={(a) => a.artistId ?? ''}
      lists={lists ?? []}
      youtube={youtube}
      fromYouTube={fromYouTube}
    />
  )
}

function DemoMusicPage() {
  const shelf: ArtistItem[] = demoArtists.map((ar) => ({ key: ar.name, name: ar.name, detail: ar.genre, cover: ar.albums[0] }))
  return (
    <Library
      albums={demoAlbums}
      artists={shelf}
      recent={recentlyPlayed}
      spotlight={demoAlbums[0]}
      kicker={t.catalog.music.addedYesterday}
      summary={t.catalog.music.summary(demoAlbums.length, demoArtists.length, demoAlbums.reduce((n, a) => n + a.tracks.length, 0))}
      artistKey={(a) => a.artist}
      playlists
    />
  )
}

function Library(props: {
  albums: Album[]
  artists: ArtistItem[]
  recent: Album[]
  spotlight: Album
  kicker: string
  summary: string
  /** What `?artiste=` holds for an album: the artist's id on a server, their name in the demo. */
  artistKey: (a: Album) => string
  playlists?: boolean
  /** The account's playlists, on a server. */
  lists?: ApiPlaylist[]
  /** The YouTube Music tab is offered (ADR 0051). */
  youtube?: boolean
  /** Albums that came from YouTube, newest first. */
  fromYouTube?: Album[]
  /** The mixes of the day, from the server's radio (lot 6). */
  mixes?: boolean
}) {
  const { albums, artists, recent, spotlight, artistKey } = props
  const [params, setParams] = useSearchParams()
  const youtube = !!props.youtube && params.get('vue') === 'youtube'
  const artist = params.get('artiste')
  const [genre, setGenre] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  useAmbient(spotlight.palette[1])

  const genres = useMemo(() => [...new Set(albums.map((a) => a.genre).filter(Boolean))].sort(compareText), [albums])
  const shown = albums.filter((a) => (!genre || a.genre === genre) && (!artist || artistKey(a) === artist))
  const artistName = artists.find((x) => x.key === artist)?.name ?? artist
  const [query, setQuery] = useState('')
  const searchable = !!props.lists // the server's music: the demo has no search

  return (
    <div className={styles.page} style={{ '--ambient': spotlight.palette[1] } as CSSProperties}>
      <header className={styles.head}>
        <h1 className={styles.pageTitle}>{t.catalog.music.title}</h1>
        {!youtube && <p className={styles.pageSub}>{props.summary}</p>}
        <ResumeMusic />
      </header>
      {props.youtube && <MusicTabs youtube={youtube} />}

      {!youtube && searchable && <MusicSearchBox onQuery={setQuery} />}

      {youtube ? (
        <YouTubeView />
      ) : searchable && query ? (
        <MusicSearchResults q={query} youtube={!!props.youtube} />
      ) : (
        <>
        <Spotlight a={spotlight} kicker={props.kicker} />

        <div className={styles.sections}>
          {props.mixes && <DailyMixes />}
          {recent.length > 0 && (
            <Shelf title={t.catalog.music.recentlyPlayed} columns={6} minItemWidth={170}>
              {recent.map((a, i) => (
                <AlbumCard key={a.id} album={a} order={i} />
              ))}
            </Shelf>
          )}

          {props.fromYouTube && props.fromYouTube.length > 0 && (
            <Shelf title={t.catalog.music.youtube.fromYouTube} columns={6} minItemWidth={170}>
              {props.fromYouTube.map((a, i) => (
                <AlbumCard key={a.id} album={a} order={i} />
              ))}
            </Shelf>
          )}

          {props.lists && (
            <section aria-labelledby="your-playlists">
              <h2 id="your-playlists" className={styles.h2}>
                {t.catalog.music.lists.yours}
              </h2>
              <div className={own.shelf}>
                <button className={own.newCard} onClick={() => setCreating(true)} style={{ '--i': 0 } as CSSProperties}>
                  <span className={own.newIcon}>
                    <ListPlus size={26} aria-hidden="true" />
                  </span>
                  <span className={own.cardText}>
                    <span className={own.cardTitle}>{t.catalog.music.lists.newOne}</span>
                    <span className={own.cardDetail}>{t.catalog.music.lists.newHint}</span>
                  </span>
                </button>
                {props.lists.map((pl, i) => (
                  <ServerPlaylistCard key={pl.id} p={pl} order={i + 1} />
                ))}
              </div>
              {creating && <CreatePlaylist onClose={() => setCreating(false)} />}
            </section>
          )}

          {props.playlists && (
            <section aria-labelledby="playlists">
              <h2 id="playlists" className={styles.h2}>
                {t.catalog.music.playlists}
              </h2>
              <div className={styles.playlists}>
                {playlists.map((pl, i) => (
                  <PlaylistCard key={pl.id} id={pl.id} order={i} />
                ))}
              </div>
            </section>
          )}

          {artists.length > 0 && (
            <Shelf title={t.catalog.music.artists} columns={8} minItemWidth={130}>
              {artists.map((ar) => (
                <button
                  key={ar.key}
                  className={styles.artist}
                  aria-pressed={artist === ar.key}
                  onClick={() => {
                    const next = new URLSearchParams(params)
                    if (artist === ar.key) next.delete('artiste')
                    else next.set('artiste', ar.key)
                    setParams(next, { preventScrollReset: true })
                    document.getElementById('albums')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
                  }}
                >
                  <span className={styles.artistDisc}>
                    <AlbumCover album={ar.cover} bare className={styles.artistArt} />
                  </span>
                  <span className={styles.artistName}>{ar.name}</span>
                  <span className={styles.artistGenre}>{ar.detail}</span>
                </button>
              ))}
            </Shelf>
          )}

          <section aria-labelledby="albums-title" id="albums" className={styles.allAlbums}>
            <header className={styles.allHead}>
              <h2 id="albums-title" className={styles.h2}>
                {artist ? t.catalog.music.albumsBy(artistName ?? '') : t.catalog.music.allAlbums}
              </h2>
              {genres.length > 1 && (
                <div className={styles.chips} role="group" aria-label={t.catalog.browse.genres}>
                  {[null, ...genres].map((g) => (
                    <button key={g ?? 'all'} className={styles.chip} aria-pressed={genre === g} onClick={() => setGenre(g)}>
                      {g ?? t.catalog.browse.allGenres}
                    </button>
                  ))}
                </div>
              )}
              {artist && (
                <button
                  className={styles.clear}
                  onClick={() => {
                    const next = new URLSearchParams(params)
                    next.delete('artiste')
                    setParams(next, { preventScrollReset: true })
                  }}
                >
                  {t.catalog.music.allArtists}
                </button>
              )}
            </header>
            <div className={styles.albumGrid} key={`${genre}-${artist}`}>
              {shown.map((a, i) => (
                <AlbumCard key={a.id} album={a} order={Math.min(i, 12)} />
              ))}
              {shown.length === 0 && <p className={styles.empty}>{t.catalog.music.noAlbum}</p>}
            </div>
          </section>
        </div>
        </>
      )}
    </div>
  )
}

/** « My music » and « YouTube Music », kept in the address (?vue=youtube). */
function MusicTabs({ youtube }: { youtube: boolean }) {
  const [params, setParams] = useSearchParams()
  const go = (on: boolean) => {
    const next = new URLSearchParams(params)
    if (on) next.set('vue', 'youtube')
    else next.delete('vue')
    next.delete('artiste')
    setParams(next, { preventScrollReset: true })
  }
  const ty = t.catalog.music.youtube
  return (
    <div className={yt.tabs} role="tablist" aria-label={t.catalog.music.title}>
      <button role="tab" className={yt.tab} aria-selected={!youtube} onClick={() => go(false)}>
        {ty.tabLibrary}
      </button>
      <button role="tab" className={yt.tab} aria-selected={youtube} onClick={() => go(true)}>
        {ty.tab}
      </button>
    </div>
  )
}

/** YouTube Music shows for administrators of a server where its module runs (ADR 0051). */
/** YouTube Music: for administrators, and the adult accounts that may download (ADR 0051). */
function useYouTubeTab() {
  const me = useMe()
  const active = useActiveModules()
  const allowed = me?.role === 'admin' || (me?.role === 'adult' && !!me.policy.downloads_allowed)
  return allowed && active.has('downloads.ytmusic') // i18n-ignore: module id
}

/** « Reprendre la musique » (lot 5): while nothing plays here, the latest song of another device, at its place. */
function ResumeMusic() {
  const p = usePlayer()
  const offer = resumable(useDeviceQueues(!p.album))
  if (p.album || !offer?.current) return null
  const name = offer.device_name || t.player.queue.otherDevice
  return (
    <Button variant="secondary" size="sm" className={styles.resume} onClick={() => void p.transfer('from', offer.device_id).catch(() => toast(t.player.queue.transferFailed))}>
      <Play size={14} fill="currentColor" strokeWidth={0} aria-hidden="true" />
      {t.player.queue.resumeFrom(offer.current.title, name)}
    </Button>
  )
}

/** « Mixes du jour » (lot 6): the radio of an artist listened to lately, one per mix, changing each day. */
function DailyMixes() {
  const p = usePlayer()
  const mixes = useResource(dailyMixesResource).data ?? []
  if (mixes.length === 0) return null
  const tm = t.player.mixes
  return (
    <Shelf title={tm.title} columns={6} minItemWidth={170}>
      {mixes.map((m, i) => (
        <div key={m.artistId} className={styles.albumCard} style={{ '--i': i, '--accent': m.album.palette[2] } as CSSProperties}>
          <div className={styles.coverWrap}>
            <button
              type="button"
              className={`${styles.albumFrame} ${styles.mixFrame}`}
              aria-label={tm.play(m.n, m.artist)}
              onClick={() => void p.startQueue('radio', m.artistId).then((ok) => ok || toast(tm.failed))}
            >
              <AlbumCover album={m.album} className={styles.albumArt} />
              <span className={styles.mixBadge} aria-hidden="true">
                {tm.badge(m.n)}
              </span>
            </button>
          </div>
          <div className={styles.albumText}>
            <span className={styles.albumTitle}>{tm.name(m.n)}</span>
            <span className={styles.albumArtist}>{tm.seed(m.artist)}</span>
          </div>
        </div>
      ))}
    </Shelf>
  )
}
