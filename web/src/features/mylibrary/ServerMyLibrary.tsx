import { BookOpen, CloudUpload, Image, Lock, Music, Pause, Play, RotateCcw, Trash2, Video, X } from 'lucide-react'
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { Blank } from '../../components/Blank'
import { Photo } from '../../components/Photo'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { EmptyState } from '../../design/primitives/EmptyState'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { useResource, useResourceIf } from '../../api/store'
import { api } from '../../lib/api'
import { artFor, tintFor } from '../../lib/library'
import { toAlbum } from '../../lib/music'
import { usePlayer } from '../../lib/player'
import { titlePath } from '../../lib/routes'
import { useMe } from '../../lib/serverSession'
import { formatBytes, formatClock, loadBooksText, t } from '../../i18n'
import { Segmented } from '../admin/ui'
import { AlbumCard } from '../music/parts'
import musicStyles from '../music/Music.module.css'
import styles from './MyLibrary.module.css'
import { PhotoGrid } from './Photos'
import { addFiles, adopt, cancel, clearDone, pause, privateAlbumsResource, privateBooksResource, privatePhotosResource, privateVideosResource, refreshSpace, resume, spaceResource, useUploads } from './uploads'
import type { Job } from './uploads'
import { PageLoading } from '../../design/primitives/PageLoading'

/*
 * « Ma bibliothèque » on a real server (ADR 0018): the account's own photos,
 * videos and music, nowhere else in the app. Uploads go on in the background; a
 * deletion is final, so it is asked for twice.
 */

/** No space for this account: the administrator gives one. */
function NoSpace() {
  const tm = t.catalog.myLibrary
  return (
    <div className={styles.page}>
      <section className={styles.soon} aria-labelledby="mine-soon">
        <span className={styles.soonGlow} aria-hidden="true" />
        <span className={styles.soonMark} aria-hidden="true">
          <Lock size={30} strokeWidth={1.5} />
        </span>
        <h1 id="mine-soon">{tm.title}</h1>
        <p>{tm.noSpace}</p>
        <p className={styles.soonNote}>{tm.quotaNote}</p>
      </section>
    </div>
  )
}

/** A clip: the whole width on a phone, a column of the grid elsewhere. */
const clipSizes = '(max-width: 700px) 100vw, 360px' // i18n-ignore: media query
/** What the server takes: pictures (HEIC has no type on some systems), videos, sound. */
const accepted = 'image/*,.heic,.heif,video/*,audio/*,.epub,.pdf' // i18n-ignore: file types

/** The books of the space, as on the shelf of /livres. */
const BookShelf = lazy(() => Promise.all([import('../books/OwnBooks'), loadBooksText()]).then(([m]) => ({ default: m.OwnBooks })))

type Removing = { id: string; title: string; album?: boolean; photo?: boolean }
type Tab = 'photo' | 'video' | 'music' | 'book'

export function ServerMyLibrary() {
  const me = useMe()
  const player = usePlayer()
  const space = useResource(spaceResource)
  const jobs = useUploads()
  const lib = space.data?.library_id ?? ''
  const videos = useResourceIf(!!lib, privateVideosResource, lib)
  const albumsRes = useResourceIf(!!lib, privateAlbumsResource, lib)
  const booksRes = useResourceIf(!!lib, privateBooksResource, lib)
  // Photos are not catalogue items: an account may have them before its library exists.
  const photosRes = useResourceIf(!!space.data && (space.data.quota_bytes > 0 || !!lib), privatePhotosResource)
  const [chosen, setTab] = useState<Tab | null>(null)
  const [dragging, setDragging] = useState(false)
  const [removing, setRemoving] = useState<Removing | null>(null)
  const [busy, setBusy] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const tm = t.catalog.myLibrary

  // Uploads left open by an earlier visit: listed, they go on once their file is chosen again.
  useEffect(() => {
    if (space.data) adopt(space.data.uploads)
  }, [space.data])

  const albumList = useMemo(() => (albumsRes.data ?? []).map(toAlbum), [albumsRes.data])

  if (space.status === 'error' && !space.data) return <EmptyState icon={Lock} title={tm.title} text={tm.loadFailed} />
  if (!space.data) return <div className={styles.page}><PageLoading shape="list" /></div>
  const { quota_bytes: quota, used_bytes: used, reserved_bytes: reserved } = space.data
  if (quota <= 0 && !lib) return <NoSpace />

  const videoList = videos.data ?? []
  const photoList = photosRes.data ?? []
  const bookList = booksRes.data ?? []
  // Until a tab is chosen: the first that holds something.
  const tab: Tab = chosen ?? (photoList.length ? 'photo' : videoList.length ? 'video' : albumList.length ? 'music' : bookList.length ? 'book' : 'photo')
  const pct = quota > 0 ? Math.min(1, (used + reserved) / quota) : 1
  const free = Math.max(0, quota - used - reserved)
  const empty = videoList.length === 0 && albumList.length === 0 && photoList.length === 0 && bookList.length === 0
  const canAdd = quota > 0
  const add = (files: FileList | null) => {
    if (canAdd && files && files.length > 0) void addFiles(Array.from(files))
  }
  const remove = async () => {
    if (!removing) return
    setBusy(true)
    try {
      const what = removing.photo ? 'photos' : 'items' // i18n-ignore: API path
      await api(`/api/v1/me/library/${what}/${encodeURIComponent(removing.id)}`, {
        method: 'DELETE',
        headers: { 'X-Confirm-Delete': 'item' },
      })
      if (removing.album && player.album?.id === removing.id) player.close()
      toast(tm.removed(removing.title))
      setRemoving(null)
      refreshSpace()
    } catch {
      toast(tm.removeFailed)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className={styles.page}
      style={{ '--hue': me?.color || 'var(--accent)' } as CSSProperties}
      onDragOver={(e) => {
        if (!canAdd || !e.dataTransfer.types.includes('Files')) return
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(e) => e.currentTarget === e.target && setDragging(false)}
      onDrop={(e) => {
        e.preventDefault()
        setDragging(false)
        add(e.dataTransfer.files)
      }}
    >
      <header className={styles.head}>
        <div>
          <p className={styles.private}>
            <Lock size={13} aria-hidden="true" /> {tm.private}
          </p>
          <h1 className={styles.title}>{tm.title}</h1>
        </div>
        {/* The gauge only with a space to measure: « 0 o sur 0 o » says nothing. */}
        {quota > 0 && (
          <div className={styles.quota}>
            <div className={styles.quotaText}>
              <span>
                <b className="tabular">{formatBytes(used)}</b> {tm.of} {formatBytes(quota)}
              </span>
              <span className={styles.quotaFree}>{tm.free(formatBytes(free))}</span>
            </div>
            <div
              className={styles.quotaBar}
              role="meter"
              aria-label={tm.used}
              aria-valuemin={0}
              aria-valuemax={Math.max(quota, 1)}
              aria-valuenow={Math.min(used + reserved, Math.max(quota, 1))}
              aria-valuetext={`${formatBytes(used)} ${tm.of} ${formatBytes(quota)}`}
            >
              <span style={{ transform: `scaleX(${pct})` }} data-high={pct > 0.85 || undefined} />
            </div>
          </div>
        )}
        {canAdd && !empty && (
          <button className={styles.primary} onClick={() => input.current?.click()}>
            <CloudUpload size={17} aria-hidden="true" /> {tm.addFiles}
          </button>
        )}
        <input
          ref={input}
          type="file"
          multiple
          accept={accepted}
          hidden
          aria-label={tm.addFiles}
          onChange={(e) => {
            add(e.target.files)
            e.target.value = ''
          }}
        />
      </header>

      {!canAdd && <p className={styles.none}>{tm.quotaGone}</p>}

      {empty ? (
        canAdd && (
          <section className={styles.start} aria-labelledby="mine-start">
            <span className={styles.startMark} aria-hidden="true">
              <CloudUpload size={28} strokeWidth={1.5} />
            </span>
            <h2 id="mine-start">{tm.startTitle}</h2>
            <p>{tm.startText}</p>
            <Button size="md" icon={<CloudUpload size={17} />} onClick={() => input.current?.click()}>
              {tm.chooseFiles}
            </Button>
          </section>
        )
      ) : (
        <>
          <div className={styles.tabs}>
            <Segmented
              label={tm.fileType}
              value={tab}
              onChange={setTab}
              options={[
                { id: 'photo', label: tm.tabs.photo, count: photoList.length },
                { id: 'video', label: tm.tabs.video, count: videoList.length },
                { id: 'music', label: tm.tabs.music, count: albumList.length },
                { id: 'book', label: tm.tabs.book, count: bookList.length },
              ]}
            />
          </div>

          <div key={tab} className={styles.body}>
            {tab === 'photo' &&
              (photoList.length ? (
                <PhotoGrid photos={photoList} onRemove={(p) => setRemoving({ id: p.id, title: p.name, photo: true })} />
              ) : (
                <p className={styles.none}>{tm.noPhoto}</p>
              ))}

            {tab === 'video' &&
              (videoList.length ? (
                <ul className={styles.clips} aria-label={tm.tabs.video}>
                  {videoList.map((v, i) => {
                    const art = v.artwork?.find((a) => a.kind === 'thumb' || a.kind === 'still' || a.kind === 'backdrop')
                    return (
                      <li key={v.id} className={styles.clip} style={{ '--i': Math.min(i, 12) } as CSSProperties}>
                        <Link to={titlePath(v.id)} viewTransition className={styles.clipArt} aria-label={v.title}>
                          {art ? (
                            <Photo name={art.url} kind="still" sizes={clipSizes} fallback={artFor(v.id)} tint={art.dominant_color} absent="veil" className={styles.fill} />
                          ) : (
                            <Blank tint={tintFor(v.id)} icon={Video} className={styles.fill} />
                          )}
                          <span className={styles.clipPlay} aria-hidden="true">
                            <Play size={18} fill="currentColor" strokeWidth={0} />
                          </span>
                          {!!v.duration_ms && <span className={styles.duration}>{formatClock(v.duration_ms / 1000)}</span>}
                        </Link>
                        <span className={styles.clipRow}>
                          <span className={styles.clipTitle}>{v.title}</span>
                          <IconButton size="sm" label={tm.removeLabel(v.title)} onClick={() => setRemoving({ id: v.id, title: v.title })}>
                            <Trash2 size={15} aria-hidden="true" />
                          </IconButton>
                        </span>
                      </li>
                    )
                  })}
                </ul>
              ) : (
                <p className={styles.none}>{tm.noVideo}</p>
              ))}

            {tab === 'music' &&
              (albumList.length ? (
                <div className={musicStyles.albumGrid}>
                  {albumList.map((a, i) => (
                    <div key={a.id} className={styles.mineAlbum}>
                      <AlbumCard album={a} order={Math.min(i, 12)} />
                      <IconButton size="sm" className={styles.mineRemove} label={tm.removeLabel(a.title)} onClick={() => setRemoving({ id: a.id, title: a.title, album: true })}>
                        <Trash2 size={15} aria-hidden="true" />
                      </IconButton>
                    </div>
                  ))}
                </div>
              ) : (
                <p className={styles.none}>{tm.noMusic}</p>
              ))}

            {tab === 'book' &&
              (bookList.length ? (
                <Suspense fallback={<PageLoading shape="grid" />}>
                  <BookShelf books={bookList} />
                </Suspense>
              ) : (
                <p className={styles.none}>{tm.noBook}</p>
              ))}
          </div>
        </>
      )}

      {jobs.length > 0 && <UploadList jobs={jobs} />}

      {dragging && (
        <div className={styles.drop} aria-hidden="true">
          <CloudUpload size={44} strokeWidth={1.4} />
          <p>{tm.dropTitle}</p>
          <span>{tm.dropServer}</span>
        </div>
      )}

      {removing && (
        <Dialog labelledBy="mine-remove" onClose={() => !busy && setRemoving(null)} dismissable={!busy}>
          <div className={styles.confirm}>
            <h2 id="mine-remove">{removing.album ? tm.removeAlbumTitle(removing.title) : tm.removeTitle(removing.title)}</h2>
            <p>{tm.removeText}</p>
            <footer>
              <Button variant="secondary" size="md" onClick={() => setRemoving(null)} disabled={busy}>
                {t.common.cancel}
              </Button>
              <Button variant="danger" size="md" onClick={remove} busy={busy} autoFocus>
                {tm.removeConfirm}
              </Button>
            </footer>
          </div>
        </Dialog>
      )}
    </div>
  )
}

const audioName = /\.(flac|mp3|m4a|aac|ogg|oga|opus|wav|aiff?|wma|ape|wv|dsf)$/i
const bookName = /\.(epub|pdf)$/i
const imageName = /\.(jpe?g|png|gif|webp|heic|heif)$/i

/** The uploads: each with its progress, and what can be done with it now. */
function UploadList({ jobs }: { jobs: Job[] }) {
  const tm = t.catalog.myLibrary
  const done = jobs.filter((j) => j.state === 'done').length
  return (
    <aside className={styles.uploads} aria-label={tm.uploads}>
      <header className={styles.upHead}>
        <b>
          {tm.uploads} · {done}/{jobs.length}
        </b>
        {done > 0 && (
          <button className={styles.upClear} onClick={clearDone}>
            {tm.hideDone}
          </button>
        )}
      </header>
      <ul className={styles.upList}>
        {jobs.map((j) => {
          const look = j.state === 'failed' ? 'quota' : j.state === 'lost' || j.state === 'waiting' ? 'paused' : j.state
          const detail =
            j.state === 'done'
              ? tm.upDone
              : j.state === 'lost'
                ? tm.upLost
                : j.state === 'waiting' && j.id
                  ? tm.upWaiting
                  : j.state === 'waiting'
                    ? tm.upAnnounce
                    : `${formatBytes(j.sent)} ${tm.of} ${formatBytes(j.size)}`
          return (
            <li key={j.key} className={styles.upItem} data-state={look}>
              <span className={styles.upIcon} aria-hidden="true">
                {audioName.test(j.name) ? <Music size={15} /> : imageName.test(j.name) ? <Image size={15} /> : bookName.test(j.name) ? <BookOpen size={15} /> : <Video size={15} />}
              </span>
              <span className={styles.upMain}>
                <span className={styles.upName}>{j.name}</span>
                {j.state === 'failed' ? (
                  <span className={styles.upError}>{j.error}</span>
                ) : (
                  <>
                    <span className={styles.upBar} role="progressbar" aria-label={j.name} aria-valuemin={0} aria-valuemax={Math.max(j.size, 1)} aria-valuenow={j.sent}>
                      <span
                        style={{
                          transform: `scaleX(${j.size ? j.sent / j.size : 0})`,
                        }}
                      />
                    </span>
                    <span className={styles.upDetail}>{detail}</span>
                  </>
                )}
              </span>
              {j.state === 'sending' && (
                <button className={styles.upBtn} onClick={() => pause(j.key)} aria-label={tm.pauseOf(j.name)}>
                  <Pause size={14} />
                </button>
              )}
              {(j.state === 'paused' || (j.state === 'failed' && j.file && j.id)) && (
                <button className={styles.upBtn} onClick={() => void resume(j.key)} aria-label={tm.resumeOf(j.name)}>
                  <RotateCcw size={14} />
                </button>
              )}
              {j.state !== 'done' && (
                <button className={styles.upBtn} onClick={() => void cancel(j.key)} aria-label={tm.cancelOf(j.name)}>
                  <X size={14} />
                </button>
              )}
            </li>
          )
        })}
      </ul>
    </aside>
  )
}
