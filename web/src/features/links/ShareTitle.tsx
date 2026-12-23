import { Share2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link as RouterLink } from 'react-router-dom'
import { Dialog } from '../../design/primitives/Dialog'
import { Select } from '../../design/primitives/Field'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { federation, withLevel } from '../../lib/federation'
import type { Grant, Level, Link } from '../../lib/federation'
import { useMe } from '../../lib/serverSession'
import styles from './Links.module.css'

type Row = { link: Link; grants: Grant[] }

/**
 * « Partager… » on a title of this server (ADR 0050): its level on each link,
 * or its library's. Each change is saved at once, and the other server reads
 * it again.
 */
export function ShareTitle({ itemId }: { itemId: string }) {
  const tx = t.account.links.shareTitle
  const lv = t.account.links.share.levels
  const [links, setLinks] = useState<Link[] | null>(null)
  const [open, setOpen] = useState(false)
  const isAdmin = useMe()?.role === 'admin'
  const [rows, setRows] = useState<Row[]>([])
  useEffect(() => {
    let live = true
    federation.info().then(
      (info) => {
        if (!info.may_link) return
        federation.links().then((ls) => live && setLinks(ls.filter((l) => l.mine && l.state === 'active')), () => undefined)
      },
      () => undefined,
    )
    return () => {
      live = false
    }
  }, [])
  useEffect(() => {
    if (!open || !links) return
    let live = true
    Promise.all(links.map((l) => federation.grants(l.id).then((grants) => ({ link: l, grants })))).then(
      (r) => live && setRows(r),
      () => undefined,
    )
    return () => {
      live = false
    }
  }, [open, links])
  if (!links || links.length === 0) return null
  const set = (row: Row, level: Level | 'inherit') => {
    const next = withLevel(row.grants, 'item', itemId, level === 'inherit' ? null : level)
    federation.putGrants(row.link.id, next).then(
      (grants) => {
        setRows((rs) => rs.map((r) => (r.link.id === row.link.id ? { ...r, grants } : r)))
        toast(t.account.links.share.saved)
      },
      (e) => toast(e instanceof Error ? e.message : String(e)),
    )
  }
  return (
    <>
      <IconButton size="lg" label={tx.action} onClick={() => setOpen(true)}>
        <Share2 size={19} strokeWidth={1.9} aria-hidden="true" />
      </IconButton>
      {open && (
        <Dialog label={tx.action} onClose={() => setOpen(false)}>
          <div className={styles.dialog}>
            <h2>{tx.action}</h2>
            <p className={styles.muted}>{t.account.links.share.levelHelp}</p>
            <ul className={styles.rows}>
              {rows.map((row) => {
                const own = row.grants.find((g) => g.scope === 'item' && g.target_id === itemId)
                return (
                  <li key={row.link.id} className={styles.row}>
                    <span>{row.link.label || (row.link.peer_account ? `${row.link.peer_account} · ${row.link.peer_name}` : row.link.peer_name)}</span>
                    <span className={styles.levelPick}>
                      <Select aria-label={row.link.label || row.link.peer_name} value={own?.level ?? 'inherit'} onChange={(e) => set(row, e.target.value as Level | 'inherit')}>
                        <option value="inherit">{tx.inherit}</option>
                        {(['none', 'view', 'play', 'copy'] as const).map((l) => (
                          <option key={l} value={l}>
                            {lv[l]}
                          </option>
                        ))}
                      </Select>
                    </span>
                  </li>
                )
              })}
            </ul>
            {rows.some((r) => r.grants.some((g) => g.target_id === itemId && g.level === 'copy')) && (
              <p className={styles.warning}>{t.account.links.share.copyWarning}</p>
            )}
            {isAdmin && (
              <p>
                <RouterLink to="/admin/serveur/liens">{tx.manage}</RouterLink>
              </p>
            )}
          </div>
        </Dialog>
      )}
    </>
  )
}
