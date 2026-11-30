import { HardDriveDownload } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Field, Select } from '../../design/primitives/Field'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { api } from '../../lib/api'
import { federation } from '../../lib/federation'
import type { ItemSource } from '../../lib/federation'
import type { ApiItem } from '../../lib/library'
import { linkError } from './errors'
import styles from './Links.module.css'

type Lib = { id: string; name: string; kind: string; accepts_downloads?: boolean; admin?: unknown }

/**
 * A title another server shares (ADR 0050): where it comes from, and « Copier
 * sur mon serveur » when that server allows it. It decides: a refusal is said.
 */
export function CopyFromLink({ itemId, source, series }: { itemId: string; source: ItemSource & { linked: true }; series: boolean }) {
  const tx = t.account.links.copy
  const [open, setOpen] = useState(false)
  const [libs, setLibs] = useState<Lib[]>([])
  const [lib, setLib] = useState('')
  const [busy, setBusy] = useState(false)
  // A series: all of it, a season, or an episode of it.
  const [seasons, setSeasons] = useState<ApiItem[]>([])
  const [season, setSeason] = useState('')
  const [episodes, setEpisodes] = useState<ApiItem[]>([])
  const [episode, setEpisode] = useState('')
  useEffect(() => {
    if (!open || !series) return
    api<{ items: ApiItem[] }>(`/api/v1/items/${encodeURIComponent(itemId)}/children`).then(
      (p) => setSeasons(p.items),
      () => setSeasons([]),
    )
  }, [open, series, itemId])
  useEffect(() => {
    if (!season) return
    let live = true
    api<{ items: ApiItem[] }>(`/api/v1/items/${encodeURIComponent(season)}/children`).then(
      (p) => live && setEpisodes(p.items),
      () => live && setEpisodes([]),
    )
    return () => {
      live = false
    }
  }, [season])
  useEffect(() => {
    if (!open) return
    api<Lib[]>('/api/v1/libraries').then(
      (ls) => {
        const fit = ls.filter((l) => l.kind === (series ? 'series' : 'movies') && (l.accepts_downloads || l.admin))
        setLibs(fit)
        setLib((cur) => cur || fit[0]?.id || '')
      },
      () => setLibs([]),
    )
  }, [open, series])
  const start = async () => {
    setBusy(true)
    try {
      await federation.copy(episode || season || itemId, lib)
      toast(tx.started)
      setOpen(false)
    } catch (e) {
      toast(linkError(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      {source.can_copy && (
        <IconButton size="lg" label={tx.action} onClick={() => setOpen(true)}>
          <HardDriveDownload size={19} strokeWidth={1.9} aria-hidden="true" />
        </IconButton>
      )}
      <span className={styles.muted}>{tx.from(source.peer_account ? `${source.peer_name} · ${source.peer_account}` : source.peer_name)}</span>
      {open && (
        <Dialog label={tx.action} onClose={() => setOpen(false)}>
          <div className={styles.dialog}>
            <h2>{tx.action}</h2>
            {series && seasons.length > 0 && (
              <Field label={tx.what}>
                <Select
                  value={season}
                  onChange={(e) => {
                    setSeason(e.target.value)
                    setEpisode('')
                    setEpisodes([])
                  }}
                >
                  <option value="">{tx.wholeSeries}</option>
                  {seasons.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.title}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            {season && episodes.length > 0 && (
              <Field label={tx.episode}>
                <Select value={episode} onChange={(e) => setEpisode(e.target.value)}>
                  <option value="">{tx.wholeSeason}</option>
                  {episodes.map((e) => (
                    <option key={e.id} value={e.id}>
                      {e.index_number != null ? `${e.index_number}. ${e.title}` : e.title}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            {libs.length === 0 ? (
              <p className={styles.muted}>{tx.noLibrary}</p>
            ) : (
              <Field label={tx.into}>
                <Select value={lib} onChange={(e) => setLib(e.target.value)}>
                  {libs.map((l) => (
                    <option key={l.id} value={l.id}>
                      {l.name}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <footer>
              <Button variant="secondary" onClick={() => setOpen(false)}>
                {t.common.cancel}
              </Button>
              <Button onClick={start} busy={busy} disabled={!lib}>
                {tx.start}
              </Button>
            </footer>
          </div>
        </Dialog>
      )}
    </>
  )
}
