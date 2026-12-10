import { usePageTitle } from '../../lib/title'
import { ArrowDown, ArrowUp, ArrowUpDown, ListMusic, Pause, Pencil, Play, Shuffle, Trash2, X } from 'lucide-react'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { put, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { useAmbient } from '../../lib/ambient'
import { accentOf } from '../../lib/music'
import { fmtTrack } from '../../lib/musicFormat'
import { usePlayer } from '../../lib/player'
import { coversOf, moved, playlistResource, playlistsApi, refusal, toPlaylistAlbum } from '../../lib/playlists'
import type { ApiPlaylistDetail } from '../../lib/playlists'
import { t } from '../../i18n'
import { musicPointer, playlistLength } from './links'
import styles from './Music.module.css'
import { Equalizer } from './parts'
import { NameDialog, PlaylistCover } from './playlistParts'
import own from './Playlists.module.css'
import { PageLoading } from '../../design/primitives/PageLoading'
import { NotFoundPage } from '../misc/NotFoundPage'

/*
 * A playlist: its tracks in its order, each from its own album. It plays as
 * an album would; it is renamed, reordered, trimmed or deleted from here.
 * Changes show at once and are put back if the server refuses.
 */

export function PlaylistPage() {
  const { id = '' } = useParams()
  const d = useResource(playlistResource, id)
  if (d.status === 'error' && !d.data) {
    return <NotFoundPage title={t.catalog.music.lists.notFound} text={t.catalog.music.gone} away={{ to: '/musique', label: t.catalog.music.backToMusic }} />
  }
  if (!d.data) return <div className={styles.page}><PageLoading shape="album" retitle /></div>
  return <PlaylistView d={d.data} />
}

type Focus = { entry: string; act: 'up' | 'down' }

function PlaylistView({ d }: { d: ApiPlaylistDetail }) {
  const p = usePlayer()
  usePageTitle(d.name)
  const navigate = useNavigate()
  const tl = t.catalog.music.lists
  const tint = accentOf(d.id)
  const a = useMemo(() => toPlaylistAlbum(d), [d])
  const covers = useMemo(() => coversOf(d.entries), [d.entries])
  const [dialog, setDialog] = useState<'rename' | 'remove' | null>(null)
  const list = useRef<HTMLOListElement>(null)
  const [focus, setFocus] = useState<Focus | null>(null)
  // On a touch screen the rows' arrows show on demand: they would crowd every row.
  const [sorting, setSorting] = useState(false)
  useAmbient(tint)
  const current = p.album?.id === d.id
  const empty = d.entries.length === 0

  // A moved row keeps the focus on its arrow, or on the other one at an end.
  useEffect(() => {
    if (!focus || !list.current) return
    const row = list.current.querySelector(`[data-entry="${CSS.escape(focus.entry)}"]`)
    const other = focus.act === 'up' ? 'down' : 'up'
    const btn = row?.querySelector<HTMLButtonElement>(`[data-act="${focus.act}"]:not(:disabled)`) ?? row?.querySelector<HTMLButtonElement>(`[data-act="${other}"]`)
    btn?.focus()
  }, [focus, d])

  /** Shows the change at once; puts the playlist back as it was if the server refuses. */
  const change = async (next: ApiPlaylistDetail, run: () => Promise<unknown>) => {
    put(playlistResource, [d.id], next)
    try {
      await run()
    } catch (err) {
      put(playlistResource, [d.id], d)
      toast(refusal(err))
    }
  }

  const move = (i: number, to: number, act: Focus['act']) => {
    const entries = moved(d.entries, i, to)
    setFocus({ entry: d.entries[i].entry_id, act })
    void change({ ...d, entries }, () => playlistsApi.order(d.id, entries.map((e) => e.entry_id)))
  }

  const drop = (i: number) => {
    const e = d.entries[i]
    const order = d.entries.map((x) => x.entry_id)
    const entries = d.entries.filter((_, j) => j !== i)
    const left = { ...d, entries, track_count: d.track_count - 1, duration_ms: d.duration_ms - e.track.duration_ms }
    void change(left, async () => {
      await playlistsApi.drop(d.id, e.entry_id)
      toast(tl.dropped(e.track.title), { action: { label: tl.undo, run: () => void playlistsApi.restore(d.id, e.track.id, order, e.entry_id).catch((err) => toast(refusal(err))) } })
    })
    // Focus stays in the list: on the row that took its place, else the one before.
    const next = d.entries[i + 1] ?? d.entries[i - 1]
    if (next) window.requestAnimationFrame(() => list.current?.querySelector<HTMLButtonElement>(`[data-entry="${CSS.escape(next.entry_id)}"] button`)?.focus())
  }

  return (
    <div className={styles.page} style={{ '--ambient': tint, '--accent': tint } as CSSProperties}>
      <section className={styles.albumHead} aria-labelledby="playlist-title">
        <div className={styles.headCover} {...musicPointer}>
          <PlaylistCover covers={covers} tint={tint} className={own.headArt} />
          <span className={styles.albumLight} />
        </div>
        <div className={styles.headBody}>
          <p className={styles.kicker}>{tl.kicker}</p>
          <h1 id="playlist-title" className={styles.albumName}>
            {d.name}
          </h1>
          <p className={styles.spotMeta}>
            <span>{playlistLength(d)}</span>
          </p>
          <div className={`${styles.spotActions} ${own.actions}`}>
            <Button
              size="lg"
              disabled={empty}
              icon={current && p.playing ? <Pause size={20} fill="currentColor" strokeWidth={0} /> : <Play size={20} fill="currentColor" strokeWidth={0} />}
              onClick={() => (current ? p.toggle() : p.play(a))}
            >
              {current ? (p.playing ? t.catalog.music.pause : t.catalog.music.resume) : t.catalog.music.listen}
            </Button>
            <IconButton size="lg" label={t.catalog.music.shuffleLabel} disabled={empty} onClick={() => p.play(a, Math.floor(Math.random() * a.tracks.length), { shuffle: true })}>
              <Shuffle size={18} aria-hidden="true" />
            </IconButton>
            {!empty && (
              <IconButton size="lg" label={tl.sort} aria-pressed={sorting} className={own.touchOnly} onClick={() => setSorting((s) => !s)}>
                <ArrowUpDown size={18} aria-hidden="true" />
              </IconButton>
            )}
            <IconButton size="lg" label={tl.rename} onClick={() => setDialog('rename')}>
              <Pencil size={18} aria-hidden="true" />
            </IconButton>
            <IconButton size="lg" label={tl.remove} onClick={() => setDialog('remove')}>
              <Trash2 size={18} aria-hidden="true" />
            </IconButton>
          </div>
          {current && p.failed && <p className={styles.failed}>{t.catalog.music.playFailed}</p>}
        </div>
      </section>

      {empty ? (
        <div className={own.empty}>
          <ListMusic size={28} aria-hidden="true" />
          <h2>{tl.empty}</h2>
          <p>{tl.emptyText}</p>
          <Link to="/musique#albums" viewTransition className={styles.artistLink}>
            {tl.browse}
          </Link>
        </div>
      ) : (
        <ol ref={list} className={styles.tracklist} aria-label={t.catalog.music.trackList} data-sorting={sorting || undefined}>
          {d.entries.map((e, i) => {
            const tr = e.track
            const on = current && p.index === i
            const missing = !tr.available
            return (
              <li key={e.entry_id} data-entry={e.entry_id} className={own.line} style={{ '--i': Math.min(i, 12) } as CSSProperties}>
                <button className={styles.trackRow} data-on={on || undefined} disabled={missing} onClick={() => (on ? p.toggle() : p.play(a, i))}>
                  <span className={styles.trackN}>
                    {on ? <Equalizer paused={!p.playing} /> : <span className={styles.trackNum}>{i + 1}</span>}
                    <span className={styles.trackPlay} aria-hidden="true">
                      {on && p.playing ? <Pause size={14} fill="currentColor" strokeWidth={0} /> : <Play size={14} fill="currentColor" strokeWidth={0} />}
                    </span>
                  </span>
                  <span className={styles.trackMain}>
                    <span className={styles.trackTitle}>{tr.title}</span>
                    <span className={styles.trackArtist}>{missing ? t.catalog.music.missing : `${tr.artist} · ${e.album_title}`}</span>
                  </span>
                  <span className={`${styles.trackTime} ${own.time} tabular`}>{fmtTrack(tr.duration_ms / 1000)}</span>
                </button>
                <span className={own.rowActions}>
                  {/* i18n-ignore: tooltip side */}
                  <IconButton size="sm" label={tl.moveUp(tr.title)} tooltip="none" data-act="up" disabled={i === 0} onClick={() => move(i, i - 1, 'up')}>
                    <ArrowUp size={15} aria-hidden="true" />
                  </IconButton>
                  {/* i18n-ignore: tooltip side */}
                  <IconButton size="sm" label={tl.moveDown(tr.title)} tooltip="none" data-act="down" disabled={i === d.entries.length - 1} onClick={() => move(i, i + 1, 'down')}>
                    <ArrowDown size={15} aria-hidden="true" />
                  </IconButton>
                  {/* i18n-ignore: tooltip side */}
                  <IconButton size="sm" label={tl.drop(tr.title)} tooltip="none" onClick={() => drop(i)}>
                    <X size={15} aria-hidden="true" />
                  </IconButton>
                </span>
              </li>
            )
          })}
        </ol>
      )}

      {dialog === 'rename' && (
        <NameDialog
          title={tl.renameTitle}
          initial={d.name}
          submit={tl.save}
          onClose={() => setDialog(null)}
          onSubmit={async (name) => {
            await playlistsApi.rename(d.id, name)
            setDialog(null)
          }}
        />
      )}
      {dialog === 'remove' && (
        <RemoveDialog
          name={d.name}
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            await playlistsApi.remove(d.id)
            toast(tl.removed(d.name))
            navigate('/musique', { replace: true, viewTransition: true })
          }}
        />
      )}
    </div>
  )
}

function RemoveDialog({ name, onClose, onConfirm }: { name: string; onClose: () => void; onConfirm: () => Promise<void> }) {
  const tl = t.catalog.music.lists
  const head = useId()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  return (
    <Dialog labelledBy={head} onClose={onClose} dismissable={!busy}>
      <div className={own.dialog}>
        <h2 id={head}>{tl.removeTitle(name)}</h2>
        <p>{tl.removeText}</p>
        {error && (
          <p className={own.error} role="alert">
            {error}
          </p>
        )}
        <footer>
          <Button variant="ghost" onClick={onClose} data-autofocus>
            {tl.cancel}
          </Button>
          <Button
            variant="danger"
            busy={busy}
            onClick={async () => {
              setBusy(true)
              try {
                await onConfirm()
              } catch (err) {
                setError(refusal(err))
                setBusy(false)
              }
            }}
          >
            {tl.removeConfirm}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}
