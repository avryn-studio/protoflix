import { ListVideo, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { ApiError } from '../../lib/api'
import { playlistsApi } from '../../lib/livetv'
import { ModuleOffNote } from './ModuleOffNote'
import type { Playlist } from '../../lib/livetv'
import styles from './Playlists.module.css'
import { Switch } from '../../design/primitives/Switch'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'

const err = (e: unknown) => (e instanceof ApiError ? (Object.values(e.fields)[0] ?? e.message) : t.manage.playlists.noAnswer)

/**
 * IPTV playlists (M3U) next to the Freebox: free, legal channels (FAST
 * services, public broadcasters' official streams) the admin chooses.
 */
export function Playlists() {
  const [lists, setLists] = useState<Playlist[] | null>(null)
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [local, setLocal] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [confirm, setConfirm] = useState<string | null>(null)
  const [off, setOff] = useState(false)

  const load = useCallback(() => {
    playlistsApi
      .list()
      .then((l) => {
        setOff(false)
        setLists(l)
      })
      .catch((e: unknown) => {
        setOff(e instanceof ApiError && e.code === 'module_disabled')
        setLists(null)
      })
  }, [])
  useEffect(load, [load])

  const run = (key: string, p: Promise<unknown>, after?: () => void) => {
    setBusy(key)
    setError('')
    p.then(() => {
      after?.()
      load()
    })
      .catch((e) => setError(err(e)))
      .finally(() => setBusy(null))
  }

  if (off) return <ModuleOffNote id="livetv.iptv" text={t.manage.playlists.off} /> // i18n-ignore: module id
  if (lists === null) return null
  const tp = t.manage.playlists

  return (
    <div className={styles.wrap}>
      <div className={styles.head}>
        <span className={styles.icon} aria-hidden="true">
          <ListVideo size={15} />
        </span>
        <span>
          <b>{tp.title}</b>
          <small>{tp.text}</small>
        </span>
      </div>

      {lists.length > 0 && (
        <ul className={styles.list}>
          {lists.map((l) => (
            <li key={l.id} className={styles.item} data-off={!l.enabled || undefined}>
              <span className={styles.itemText}>
                <b>{l.name}</b>
                <small>
                  {tp.channels(l.channels)}
                  {l.xmltv_url ? tp.guide : tp.noGuide}
                  {l.allow_local ? tp.localAllowed : ''}
                </small>
                {l.last_error && <small className={styles.bad}>{l.last_error}</small>}
              </span>
              {confirm === l.id ? (
                <span className={styles.confirm}>
                  {tp.deleteAsk}
                  <Button variant="danger" size="sm" onClick={() => run(l.id, playlistsApi.remove(l.id), () => setConfirm(null))}>
                    {t.common.delete}
                  </Button>
                  <Button variant="secondary" size="sm" onClick={() => setConfirm(null)}>
                    {t.common.cancel}
                  </Button>
                </span>
              ) : (
                <>
                  <button className={styles.iconBtn} onClick={() => run(l.id, playlistsApi.refresh(l.id))} disabled={busy === l.id} aria-label={tp.refresh(l.name)}>
                    <RefreshCw size={14} className={busy === l.id ? styles.spin : undefined} />
                  </button>
                  <button className={styles.iconBtn} onClick={() => setConfirm(l.id)} aria-label={tp.remove(l.name)}>
                    <Trash2 size={14} />
                  </button>
                  <Switch label={l.enabled ? tp.disable(l.name) : tp.enable(l.name)} checked={l.enabled} onChange={(on) => run(l.id, playlistsApi.update(l.id, { enabled: on }))} />
                </>
              )}
            </li>
          ))}
        </ul>
      )}

      <form
        className={styles.add}
        onSubmit={(e) => {
          e.preventDefault()
          if (!name.trim() || !url.trim()) return
          run('add', playlistsApi.add({ name: name.trim(), url: url.trim(), allow_local: local }), () => {
            setName('')
            setUrl('')
            setLocal(false)
          })
        }}
      >
        <input className={styles.input} placeholder={tp.namePlaceholder} value={name} onChange={(e) => setName(e.target.value)} maxLength={80} aria-label={tp.nameLabel} />
        <input className={`${styles.input} ${styles.mono}`} placeholder={tp.urlPlaceholder} value={url} onChange={(e) => setUrl(e.target.value)} spellCheck={false} aria-label={tp.urlLabel} />
        <label className={styles.check}>
          <input type="checkbox" checked={local} onChange={(e) => setLocal(e.target.checked)} />
          {tp.local}
        </label>
        <Button type="submit" variant="contrast" size="md" disabled={busy === 'add' || !name.trim() || !url.trim()}>
          <Plus size={14} aria-hidden="true" /> {busy === 'add' ? tp.importing : tp.add}
        </Button>
      </form>
      {error && (
        <p className={styles.bad} role="alert">
          {error}
        </p>
      )}
    </div>
  )
}
