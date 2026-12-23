import type { ApiNotification } from '../../api/resources/notifications'
import type { Notification } from '../../data/mock'
import { formatRelative } from '../../i18n'
import { titlePath } from '../../lib/routes'
import { whatOf, words } from './words'

const num = (s: string | undefined) => (s === undefined || s === '' ? null : Number(s))

/** A notification of the server, in the words of the interface (it carries a kind and values, never a sentence). */
export function sayNotice(n: ApiNotification, unread: boolean, now = new Date()): Notification {
  const p = n.params
  const say = words().news
  const kind = n.kind as keyof typeof say
  const arrived = kind === 'title.arrived' // i18n-ignore: a notification's kind
  return {
    id: n.id,
    kind: arrived ? 'added' : 'request',
    title: whatOf({ title: p.title ?? '', year: num(p.year), season: num(p.season) }),
    body: say[kind](p.from ?? ''),
    time: formatRelative(n.at),
    today: new Date(n.at).toDateString() === now.toDateString(),
    unread,
    to: kind === 'request.new' ? '/admin/demandes' : arrived && p.item ? titlePath(p.item) : '/demandes',
  }
}
