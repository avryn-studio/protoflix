import { Check, CheckCheck, Clapperboard, HardDrive, ScanLine, Tv } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { useNavigate } from 'react-router-dom'
import type { Notification, NotificationKind } from '../../data/mock'
import { mediaSrc } from '../../lib/media'
import { useSlidingIndicator } from '../../lib/motion'
import { t } from '../../i18n'
import styles from './NotificationsPanel.module.css'

const kindIcon: Record<NotificationKind, LucideIcon> = {
  episode: Tv,
  added: Clapperboard,
  library: ScanLine,
  storage: HardDrive,
}

/** "Il y a…" means today; anything else is earlier. */
// i18n-ignore: the demo's notification times, in French
const isToday = (n: Notification) => n.time.startsWith('Il y a')

type Props = {
  items: Notification[]
  onRead: (id: string) => void
  onReadAll: () => void
  close: () => void
}

export function NotificationsPanel({ items, onRead, onReadAll, close }: Props) {
  const [filter, setFilter] = useState<'all' | 'unread'>('all')
  const navigate = useNavigate()
  const tabs = useRef<HTMLDivElement>(null)
  const pill = useSlidingIndicator(tabs, '[aria-selected="true"]', filter)
  const unread = items.filter((n) => n.unread).length
  const shown = filter === 'unread' ? items.filter((n) => n.unread) : items
  const groups = [
    { label: t.shell.notifications.today, rows: shown.filter(isToday) },
    { label: t.shell.notifications.earlier, rows: shown.filter((n) => !isToday(n)) },
  ].filter((g) => g.rows.length)

  const open = (n: Notification) => {
    onRead(n.id)
    navigate(n.to, { viewTransition: true })
    close()
  }

  // Cascade order runs across groups.
  const orderOf = (n: Notification) => shown.indexOf(n)

  return (
    <div className={styles.panel}>
      <header className={styles.head}>
        <h2 className={styles.title}>
          {t.shell.notifications.title}
          {unread > 0 && (
            <span key={unread} className={styles.count}>
              {unread}
            </span>
          )}
        </h2>
        {/* Nothing yet: nothing to mark or to filter. */}
        {items.length > 0 && (
          <button className={styles.readAll} onClick={onReadAll} disabled={unread === 0}>
            <CheckCheck size={15} aria-hidden="true" />
            {t.shell.notifications.readAll}
          </button>
        )}
      </header>

      <div className={styles.tabs} role="tablist" aria-label={t.shell.notifications.filter} ref={tabs} hidden={items.length === 0}>
        <span className={styles.pill} style={pill} aria-hidden="true" />
        {(['all', 'unread'] as const).map((f) => (
          <button
            key={f}
            role="tab"
            aria-selected={filter === f}
            className={styles.tab}
            onClick={() => setFilter(f)}
          >
            {f === 'all' ? t.shell.notifications.all : t.shell.notifications.unread}
            {f === 'unread' && unread > 0 && <span className={styles.tabCount}>{unread}</span>}
          </button>
        ))}
      </div>

      <div className={styles.scroll} key={filter}>
        {groups.length > 0 ? (
          groups.map((g) => (
            <section key={g.label} className={styles.group}>
              <h3 className={styles.groupLabel}>{g.label}</h3>
              <ul className={styles.list}>
                {g.rows.map((n) => {
                  const Icon = kindIcon[n.kind]
                  const i = orderOf(n)
                  return (
                    <li key={n.id} className={styles.row} style={{ '--i': i } as CSSProperties}>
                      <button className={styles.item} data-unread={n.unread || undefined} onClick={() => open(n)}>
                        <span className={styles.visual} data-kind={n.kind}>
                          {n.image ? (
                            <img {...mediaSrc(n.image.name, n.image.kind)} sizes="64px" alt="" decoding="async" />
                          ) : (
                            <Icon size={18} strokeWidth={1.8} aria-hidden="true" />
                          )}
                        </span>
                        <span className={styles.text}>
                          <span className={styles.itemTitle}>{n.title}</span>
                          <span className={styles.body}>{n.body}</span>
                          <span className={styles.time}>{n.time}</span>
                        </span>
                      </button>
                      {n.unread && (
                        <>
                          <span className={styles.dot} aria-hidden="true" />
                          <button
                            className={styles.markRead}
                            aria-label={t.shell.notifications.markRead(n.title)}
                            onClick={() => onRead(n.id)}
                          >
                            <Check size={14} strokeWidth={2.4} aria-hidden="true" />
                          </button>
                        </>
                      )}
                    </li>
                  )
                })}
              </ul>
            </section>
          ))
        ) : (
          <div className={styles.empty}>
            <span className={styles.emptyMark}>
              <CheckCheck size={22} aria-hidden="true" />
            </span>
            <p>{t.shell.notifications.emptyTitle}</p>
            <span>{t.shell.notifications.emptyText}</span>
          </div>
        )}
      </div>
    </div>
  )
}
