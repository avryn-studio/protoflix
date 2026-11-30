import { Check, ListMusic, Music, Play, Plus } from 'lucide-react'
import { useId, useState } from 'react'
import type { CSSProperties, FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useResource } from '../../api/store'
import { Blank } from '../../components/Blank'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Field, TextInput } from '../../design/primitives/Field'
import { toast } from '../../design/primitives/toast'
import { accentOf } from '../../lib/music'
import { playlistsApi, playlistsResource, refusal } from '../../lib/playlists'
import type { ApiPlaylist } from '../../lib/playlists'
import { formatRelative, t } from '../../i18n'
import { musicPointer, playlistLength, playlistPath } from './links'
import styles from './Playlists.module.css'

/*
 * The parts of playlists the other music pages share: their cover, their
 * card, the dialog that names one, and the one that adds tracks to one.
 */

/**
 * Four covers in a square when the playlist spans four albums, else one:
 * the first album that has a cover. A plain ground when there is none.
 */
export function PlaylistCover({ covers, tint, className }: { covers: string[]; tint: string; className?: string }) {
  const four = covers.length >= 4
  return (
    <span className={`${styles.cover} ${className ?? ''}`} data-four={four || undefined} aria-hidden="true">
      {covers.length === 0 ? (
        <Blank tint={tint} icon={ListMusic} />
      ) : four ? (
        covers.slice(0, 4).map((src) => <CoverImage key={src} srcs={[src]} tint={tint} />)
      ) : (
        <CoverImage key={covers.join()} srcs={covers} tint={tint} />
      )}
    </span>
  )
}

/** A cover, trying the next address when one has no picture. */
function CoverImage({ srcs, tint }: { srcs: string[]; tint: string }) {
  const [at, setAt] = useState(0)
  const [ok, setOk] = useState(false)
  const src = srcs[at]
  return (
    <span className={styles.coverCell}>
      {!ok && <Blank tint={tint} loading={!!src} icon={src ? null : Music} />}
      {src && <img key={src} src={src} alt="" decoding="async" loading="lazy" draggable={false} data-ok={ok || undefined} onLoad={() => setOk(true)} onError={() => setAt((i) => i + 1)} />}
    </span>
  )
}

export function PlaylistCard({ p, order }: { p: ApiPlaylist; order: number }) {
  const tint = accentOf(p.id)
  return (
    <Link to={playlistPath(p.id)} viewTransition className={styles.card} style={{ '--i': order, '--accent': tint } as CSSProperties} {...musicPointer}>
      <PlaylistCover covers={p.cover_url ? [p.cover_url] : []} tint={tint} className={styles.cardCover} />
      <span className={styles.cardText}>
        <span className={styles.cardTitle}>{p.name}</span>
        <span className={styles.cardDetail}>{playlistLength(p)}</span>
        <span className={styles.cardWhen}>{t.catalog.music.lists.updated(formatRelative(p.updated_at))}</span>
      </span>
      <span className={styles.cardGo} aria-hidden="true">
        <Play size={15} fill="currentColor" strokeWidth={0} />
      </span>
    </Link>
  )
}

/** Names a playlist: a new one, or a new name. Stays open on a refusal, with why. */
export function NameDialog({ title, initial, submit, onSubmit, onClose }: { title: string; initial: string; submit: string; onSubmit: (name: string) => Promise<unknown>; onClose: () => void }) {
  const tl = t.catalog.music.lists
  const head = useId()
  const [name, setName] = useState(initial)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const send = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return setError(tl.nameInvalid)
    setBusy(true)
    try {
      await onSubmit(name.trim())
    } catch (err) {
      setError(refusal(err, true))
      setBusy(false)
    }
  }
  return (
    <Dialog labelledBy={head} onClose={onClose} dismissable={!busy}>
      <form className={styles.dialog} onSubmit={send}>
        <h2 id={head}>{title}</h2>
        <Field label={tl.name} error={error}>
          <TextInput value={name} maxLength={200} onChange={(e) => {
              setName(e.target.value)
              setError('')
            }} data-autofocus onFocus={(e) => e.currentTarget.select()} />
        </Field>
        <footer>
          <Button type="button" variant="ghost" onClick={onClose}>
            {tl.cancel}
          </Button>
          <Button type="submit" busy={busy}>
            {submit}
          </Button>
        </footer>
      </form>
    </Dialog>
  )
}

/** Creates a playlist from the music page, then opens it. */
export function CreatePlaylist({ onClose }: { onClose: () => void }) {
  const tl = t.catalog.music.lists
  const navigate = useNavigate()
  const count = useResource(playlistsResource).data?.length ?? 0
  return (
    <NameDialog
      title={tl.newOne}
      initial={tl.defaultName(count + 1)}
      submit={tl.create}
      onClose={onClose}
      onSubmit={async (name) => {
        const d = await playlistsApi.create(name)
        onClose()
        navigate(playlistPath(d.id), { viewTransition: true })
      }}
    />
  )
}

/**
 * Adds tracks (one, or a whole album) to a playlist: the account's lists
 * to pick from, or a new one named after what is added.
 */
export function AddToPlaylist({ trackIds, what, onClose }: { trackIds: string[]; what: string; onClose: () => void }) {
  const tl = t.catalog.music.lists
  const head = useId()
  const navigate = useNavigate()
  const lists = useResource(playlistsResource)
  const [creating, setCreating] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState('')

  const done = (id: string, name: string) => {
    onClose()
    toast(tl.added(name), { action: { label: tl.open, run: () => navigate(playlistPath(id), { viewTransition: true }) } })
  }
  const addTo = async (p: { id: string; name: string }) => {
    setBusy(p.id)
    setError('')
    try {
      await playlistsApi.add(p.id, trackIds)
      done(p.id, p.name)
    } catch (err) {
      setError(refusal(err))
      setBusy(null)
    }
  }

  if (creating) {
    return (
      <NameDialog
        title={tl.newOne}
        initial={what}
        submit={tl.createAndAdd}
        onClose={onClose}
        onSubmit={async (name) => {
          const d = await playlistsApi.create(name)
          await playlistsApi.add(d.id, trackIds)
          done(d.id, d.name)
        }}
      />
    )
  }

  return (
    <Dialog labelledBy={head} onClose={onClose}>
      <div className={styles.dialog}>
        <h2 id={head}>{tl.adding(what)}</h2>
        <button className={styles.pickNew} onClick={() => setCreating(true)} data-autofocus>
          <span className={styles.pickIcon}>
            <Plus size={20} aria-hidden="true" />
          </span>
          {tl.newOne}
        </button>
        {lists.data && lists.data.length === 0 && <p className={styles.none}>{tl.none}</p>}
        {lists.data && lists.data.length > 0 && (
          <ul className={styles.pickList}>
            {lists.data.map((p) => (
              <li key={p.id}>
                <button className={styles.pick} onClick={() => addTo(p)} disabled={busy !== null} aria-busy={busy === p.id || undefined}>
                  <PlaylistCover covers={p.cover_url ? [p.cover_url] : []} tint={accentOf(p.id)} className={styles.pickCover} />
                  <span className={styles.cardText}>
                    <span className={styles.cardTitle}>{p.name}</span>
                    <span className={styles.cardDetail}>{playlistLength(p)}</span>
                  </span>
                  {busy === p.id && <Check size={18} aria-hidden="true" className={styles.pickBusy} />}
                </button>
              </li>
            ))}
          </ul>
        )}
        {lists.status === 'error' && <p className={styles.error}>{tl.failed}</p>}
        {error && (
          <p className={styles.error} role="alert">
            {error}
          </p>
        )}
        <footer>
          <Button variant="ghost" onClick={onClose}>
            {tl.cancel}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}
