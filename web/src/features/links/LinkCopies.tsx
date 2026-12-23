import { HardDriveDownload } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link as RouterLink } from 'react-router-dom'
import { formatBytes, formatRelative, t } from '../../i18n'
import { federation } from '../../lib/federation'
import type { Copy } from '../../lib/federation'
import { useMe } from '../../lib/serverSession'
import styles from './Links.module.css'

/**
 * The copies asked of linked servers (ADR 0050), beside the downloads: same
 * place to look, their own line each. Read again every two seconds while
 * one is moving.
 */
export function LinkCopies({ headingClass, onLinksPage }: { headingClass?: string; onLinksPage?: boolean }) {
  const tx = t.account.links.copies
  const isAdmin = useMe()?.role === 'admin'
  const [copies, setCopies] = useState<Copy[]>([])
  const [peers, setPeers] = useState<Record<string, string>>({})
  useEffect(() => {
    let stop = false
    let timer = 0
    const load = () =>
      federation.myCopies().then(
        (c) => {
          if (stop) return
          setCopies(c)
          if (c.some((x) => x.state === 'queued' || x.state === 'running')) timer = window.setTimeout(load, 2000)
        },
        () => undefined,
      )
    load()
    federation.links().then((ls) => !stop && setPeers(Object.fromEntries(ls.map((l) => [l.id, l.label || l.peer_name]))), () => undefined)
    return () => {
      stop = true
      window.clearTimeout(timer)
    }
  }, [])
  // The last 30 days: older ones are in the link's page.
  const [since] = useState(() => Date.now() - 30 * 86_400_000)
  const shown = copies.filter((c) => c.state === 'queued' || c.state === 'running' || Date.parse(c.updated_at) > since)
  if (shown.length === 0) return null
  return (
    <section aria-labelledby="dl-links">
      <h2 id="dl-links" className={headingClass}>
        {tx.fromLinks}
      </h2>
      <ul className={styles.copies}>
        {shown.map((c) => {
          const share = c.bytes_total > 0 ? Math.min(1, c.bytes_done / c.bytes_total) : 0
          return (
            <li key={c.id} className={styles.copy} data-state={c.state}>
              <HardDriveDownload size={18} aria-hidden="true" />
              <div className={styles.copyBody}>
                <p className={styles.copyTitle}>{c.title}</p>
                <p className={styles.muted}>
                  {[peers[c.link_id] && t.account.links.card.sharedBy(peers[c.link_id]), tx.state[c.state],
                    c.state === 'running' ? tx.progress(formatBytes(c.bytes_done), formatBytes(c.bytes_total)) : formatRelative(c.updated_at)]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
                {(c.state === 'running' || c.state === 'queued') && (
                  <span className={styles.bar} style={{ '--share': share } as CSSProperties} role="progressbar" aria-valuenow={Math.round(share * 100)} aria-valuemin={0} aria-valuemax={100} />
                )}
              </div>
              {!onLinksPage && isAdmin && (
                <RouterLink to={`/admin/serveur/liens/${encodeURIComponent(c.link_id)}`} className={styles.muted}>
                  {tx.where}
                </RouterLink>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
