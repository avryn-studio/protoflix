import { use } from 'react'
import { isUnread, markAllRead, markRead, useRead } from '../../api/resources/notifications'
import type { ApiNotification } from '../../api/resources/notifications'
import type { Notification } from '../../data/mock'
import { formatRelative, loadConsoleText, t } from '../../i18n'
import { sayNotice } from '../../features/requests/notice'
import { titlePath } from '../../lib/routes'
import { useMe } from '../../lib/serverSession'
import { NotificationsPanel } from './NotificationsPanel'

/** A notification in words, and the page it is about; null for a kind this version does not know. */
export function inWords(n: ApiNotification, admin = true): Pick<Notification, 'kind' | 'title' | 'body' | 'to'> | null {
  const p = n.params
  const w = t.shell.notifications.words
  switch (n.kind) {
    case 'wish.arrived': // i18n-ignore: kind
      return { kind: 'added', title: w.wishArrived, body: w.wishArrivedText(p.name ?? ''), to: titlePath(p.item ?? '') }
    case 'advice.received': // i18n-ignore: kind
      return { kind: 'episode', title: w.advice(p.from ?? ''), body: w.adviceText, to: '/' }
    case 'download.done': // i18n-ignore: kind
      return { kind: 'added', title: w.downloadDone, body: p.name ?? '', to: '/telechargements' }
    case 'download.failed': // i18n-ignore: kind
      return { kind: 'storage', title: w.downloadFailed, body: p.name ?? '', to: '/telechargements' }
    case 'federation.link_dead': // i18n-ignore: kind
      return { kind: 'storage', title: w.linkDead, body: w.linkDeadText(p.name ?? ''), to: admin ? '/admin/serveur/liens' : '/' } // links are managed by administrators only
    case 'guardian.alert': // i18n-ignore: kind
      return { kind: 'storage', title: p.severity === 'critical' ? w.guardianCritical : w.guardianWarning, body: t.server.guardian.kinds[p.kind ?? '']?.title ?? w.guardianText, to: '/admin/serveur/gardien' }
    case 'job.failed': // i18n-ignore: kind
      return { kind: 'storage', title: w.jobFailed, body: p.label ?? '', to: '/admin/taches' }
    case 'errors.repeated': // i18n-ignore: kind
      return { kind: 'storage', title: w.errorsRepeated, body: p.message ?? '', to: '/admin/serveur/erreurs' }
    case 'update.available': // i18n-ignore: kind
      return { kind: 'library', title: w.update, body: w.updateText(p.version ?? ''), to: '/admin/serveur/mises-a-jour' }
    case 'destination.set_aside': // i18n-ignore: kind
      return { kind: 'storage', title: w.setAside, body: w.setAsideText(p.name ?? ''), to: '/admin/serveur/notifications' }
    default:
      return null
  }
}

const today = (at: string) => new Date(at).toDateString() === new Date().toDateString()
const nothing = Promise.resolve()

/** The bell's panel, with what the server says. */
export function ServerNotifications({ list, close }: { list: ApiNotification[]; close: () => void }) {
  const read = useRead()
  const admin = useMe()?.role === 'admin'
  // The guardian's words are the console's, not in the first load.
  // i18n-ignore: kind
  use(list.some((n) => n.kind === 'guardian.alert') ? loadConsoleText() : nothing)
  const items = list.flatMap((n): Notification[] => {
    if (/^(request\.(new|accepted|refused)|title\.arrived)$/.test(n.kind)) return [sayNotice(n, isUnread(n, read))]
    const w = inWords(n, admin)
    return w ? [{ ...w, id: n.id, time: formatRelative(n.at), today: today(n.at), unread: isUnread(n, read) }] : []
  })
  return <NotificationsPanel items={items} close={close} onRead={markRead} onReadAll={() => markAllRead(list)} />
}
