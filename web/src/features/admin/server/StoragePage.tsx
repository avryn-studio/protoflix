import { Captions, Database, DownloadCloud, Film, HardDrive, Image } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import type { CSSProperties } from 'react'
import { optional, serverReportResource } from '../../../api/resources/admin'
import { useResource } from '../../../api/store'
import { formatBytes, t } from '../../../i18n'
import { PageHeader } from '../ui'
import styles from './parts.module.css'
import { isLow } from './report'
import type { Report, Storage } from './report'
import own from './StoragePage.module.css'

const storeIcon: Record<string, LucideIcon> = { data: Database, artwork: Image, subtitles: Captions, transcode: Film, downloads: DownloadCloud }

/** Gestion › Serveur › Stockage: the server's own folders, and the room left where they are. */
export function StoragePage() {
  const probe = optional(useResource(serverReportResource)) as ReturnType<typeof optional<Report>>
  const ts = t.server.area.sections.storage
  const tl = t.server.machine.live
  return (
    <>
      <PageHeader title={ts.title} description={tl.storageHint} />
      {probe.state === 'loading' && <p className={styles.wait}>{tl.reading}</p>}
      {probe.state === 'missing' && <p className={styles.wait}>{tl.missing}</p>}
      {probe.state === 'failed' && <p className={styles.wait}>{tl.failed}</p>}
      {probe.state === 'ok' && (
        <div className={styles.section}>
          <div className={own.legend} aria-hidden="true">
            <span>
              <i className={own.mine} /> {t.common.brand}
            </span>
            <span>
              <i className={own.others} /> {tl.restOfDisk}
            </span>
            <span>
              <i /> {tl.free}
            </span>
          </div>
          <ul className={`${styles.rows} ${own.stores}`}>
            {probe.data.storage.map((s, i) => (
              <Store key={s.id} s={s} order={i} />
            ))}
          </ul>
        </div>
      )}
    </>
  )
}

function Store({ s, order }: { s: Storage; order: number }) {
  // Its label and note come from the server, in the account's language.
  const Icon = storeIcon[s.id] ?? HardDrive
  const total = s.total_bytes ?? 0
  const free = s.free_bytes ?? 0
  // The disk as three parts: what ProtoFlix keeps here, the rest of the disk, free space.
  const mine = total ? Math.min(1, s.used_bytes / total) : 0
  const others = total ? Math.max(0, (total - free) / total - mine) : 0
  const low = isLow(s)
  const tl = t.server.machine.live
  return (
    <li className={own.store} style={{ '--i': order } as CSSProperties} data-low={low || undefined}>
      <span className={own.icon} aria-hidden="true">
        <Icon size={18} strokeWidth={1.8} />
      </span>
      <div className={own.main}>
        <div className={own.head}>
          <b>{s.label}</b>
          <span className="tabular">{formatBytes(s.used_bytes)}</span>
        </div>
        <code className={own.path} title={s.path}>
          {s.path}
        </code>
        {s.quota_bytes ? (
          <>
            <span className={own.disk} aria-hidden="true">
              <span className={own.mine} style={{ width: `${Math.min(100, (s.used_bytes / s.quota_bytes) * 100)}%` }} />
            </span>
            <span className={own.note}>
              {tl.quota(formatBytes(s.quota_bytes))} · {s.note}
            </span>
          </>
        ) : (
          <>
            {total > 0 && (
              <span className={own.disk} role="img" aria-label={tl.freeOf(formatBytes(free), formatBytes(total))}>
                <span className={own.mine} style={{ width: `${Math.max(mine > 0 ? 0.6 : 0, mine * 100)}%` }} />
                <span className={own.others} style={{ width: `${others * 100}%` }} />
              </span>
            )}
            <span className={own.note}>
              {total > 0 && <span className={low ? own.low : undefined}>{tl.freeOnDisk(formatBytes(free), formatBytes(total))}</span>}
              {total > 0 && s.note ? ' · ' : ''}
              {s.note}
            </span>
          </>
        )}
      </div>
    </li>
  )
}
