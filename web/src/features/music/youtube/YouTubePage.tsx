import { usePageTitle } from '../../../lib/title'
import type { CSSProperties } from 'react'
import { ArrowLeft, BellPlus, BellRing, ExternalLink, Music, Play, Plus } from 'lucide-react'
import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useResource } from '../../../api/store'
import { Button } from '../../../design/primitives/Button'
import { EmptyState } from '../../../design/primitives/EmptyState'
import { useAmbient } from '../../../lib/ambient'
import { followPlaylist, isMix, unfollowPlaylist, useGetState, ytFollowsResource, ytPageResource } from '../../../lib/ytmusic'
import type { YtItem } from '../../../lib/ytmusic'
import { t } from '../../../i18n'
import base from '../Music.module.css'
import { TrackRow } from './parts'
import { usePlayYt } from './play'
import { YtShelfView } from './YouTubeView'
import styles from './YouTube.module.css'
import { PageLoading } from '../../../design/primitives/PageLoading'
import { toast } from '../../../design/primitives/toast'

/**
 * Plays an album, downloaded whole first; a playlist from its first song,
 * without waiting for all of it. « Add all » downloads all of it.
 */
function ListenAll({ it, first, list, playlist }: { it: YtItem; first?: YtItem; list?: YtItem[]; playlist?: string }) {
  const play = usePlayYt()
  const got = useGetState(it.link)
  const ty = t.catalog.music.youtube
  const coming = got?.state === 'asking' || got?.state === 'coming'
  return (
    <>
      <Button size="lg" icon={<Play size={20} fill="currentColor" strokeWidth={0} />} disabled={coming} onClick={() => void play(first ?? it, { list, playlist })}>
        {coming ? `${ty.gettingShort} ${Math.round((got?.progress ?? 0) * 100)} %` : ty.listenAll}
      </Button>
      <Button size="lg" variant="secondary" icon={<Plus size={18} />} disabled={coming || got?.state === 'ready'} onClick={() => void play(it, { add: true })}>
        {got?.state === 'ready' ? ty.added : ty.addAll}
      </Button>
    </>
  )
}

/** Follows a playlist: kept in the library, its new songs as they come. */
function FollowButton({ page }: { page: string }) {
  const r = useResource(ytFollowsResource)
  const ty = t.catalog.music.youtube
  const [busy, setBusy] = useState(false)
  if (!r.data) return null // this server cannot follow
  const f = r.data.find((x) => x.page_id === page)
  const toggle = async () => {
    setBusy(true)
    try {
      await (f ? unfollowPlaylist(page) : followPlaylist(page))
    } catch {
      toast(ty.followFailed)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Button
      size="lg"
      variant="secondary"
      icon={f ? <BellRing size={18} /> : <BellPlus size={18} />}
      aria-pressed={!!f}
      title={f ? ty.unfollowHint : ty.followHint}
      disabled={busy}
      onClick={() => void toggle()}
    >
      {f ? ty.following : ty.follow}
    </Button>
  )
}

/** Where a followed playlist stands, under its name. */
function FollowState({ page }: { page: string }) {
  const r = useResource(ytFollowsResource)
  const f = r.data?.find((x) => x.page_id === page)
  if (!f) return null
  const ty = t.catalog.music.youtube
  return <p className={styles.heroMeta}>{f.synced_at ? ty.followState(f.added, f.waiting) : ty.followFirst}</p>
}

/** An album, an artist or a playlist of YouTube Music. */
export function YouTubePage() {
  const { id = '' } = useParams()
  const r = useResource(ytPageResource, id)
  const ty = t.catalog.music.youtube
  useAmbient('#c4472f')
  usePageTitle(r.data?.title ?? (r.status === 'error' ? ty.failed : null))
  if (r.status === 'error' && !r.data) {
    return (
      <div className={base.page}>
        <EmptyState
          icon={Music}
          title={ty.failed}
          action={
            <Link to="/musique?vue=youtube" className={base.artistLink}>
              {ty.back}
            </Link>
          }
        />
      </div>
    )
  }
  const p = r.data
  if (!p) return <div className={base.page}><PageLoading shape="album" retitle /></div>
  const artist = p.kind === 'artist'
  const followable = p.kind === 'playlist' && p.id.startsWith('VL') && !isMix(p.id)
  // An album's songs share its cover: numbered rather than pictured.
  const tracks = (p.tracks ?? []).map((x) => (p.kind === 'album' ? { ...x, image: undefined } : x))
  return (
    <div className={base.page} style={{ '--ambient': '#c4472f' } as CSSProperties}>
      <Link to="/musique?vue=youtube" className={styles.back}>
        <ArrowLeft size={16} aria-hidden="true" />
        {ty.back}
      </Link>
      <header className={styles.hero} data-artist={artist || undefined}>
        <span className={styles.heroArt} data-round={artist || undefined}>
          {p.image ? <img src={p.image} alt="" referrerPolicy="no-referrer" /> : <span className={styles.blank} />}
        </span>
        <div className={styles.heroBody}>
          <p className={base.kicker}>{ty.kinds[p.kind]}</p>
          <h1 className={styles.heroTitle}>{p.title}</h1>
          <p className={styles.heroMeta}>{[p.subtitle, !artist && tracks.length > 0 ? ty.tracksCount(tracks.length) : ''].filter(Boolean).join(' · ')}</p>
          {followable && <FollowState page={p.id} />}
          <div className={styles.heroActions}>
            {p.link && <ListenAll it={p} first={p.kind === 'playlist' ? tracks[0] : undefined} list={p.kind === 'playlist' ? tracks : undefined} playlist={p.kind === 'playlist' ? p.id : undefined} />}
            {followable && <FollowButton page={p.id} />}
            <a
              className={styles.external}
              href={p.kind === 'artist' ? `https://music.youtube.com/channel/${p.id}` : p.link}
              target="_blank"
              rel="noreferrer noopener"
            >
              <ExternalLink size={15} aria-hidden="true" />
              {ty.openOnYouTube}
            </a>
          </div>
        </div>
      </header>
      <div className={base.sections}>
        {tracks.length > 0 && (
          <section aria-labelledby="yt-tracks">
            {artist && (
              <h2 id="yt-tracks" className={base.h2}>
                {ty.topSongs}
              </h2>
            )}
            <ol className={styles.list} aria-labelledby={artist ? 'yt-tracks' : undefined}>
              {tracks.map((it, i) => (
                <TrackRow key={`${it.id}-${i}`} it={it} list={p.kind === 'album' ? undefined : tracks} playlist={p.kind === 'playlist' ? p.id : undefined} n={i + 1} order={Math.min(i, 14)} />
              ))}
            </ol>
          </section>
        )}
        {(p.shelves ?? []).map((s) => (
          <YtShelfView key={s.id} s={s} />
        ))}
      </div>
    </div>
  )
}
