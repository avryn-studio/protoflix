import type { DebridHosters } from '../../lib/downloads'
import { formatBytes, formatDate, formatTime, t } from '../../i18n'
import type { Host } from './inspect'

/** The server's list, shaped for the page. */
export const hostsOf = (list: DebridHosters | null): Host[] | null =>
  list &&
  list.hosters.map((h) => ({
    host: h.domains[0] ?? h.name,
    domains: h.domains,
    name: h.name,
    status: h.state,
    servedAt: h.served_at,
    refusedAt: h.refused_at,
    quota: h.quota,
    usedToday: h.used_today,
  }))

/** The links of these do not arrive now: refused by Mega-Debrid, or down in its list. */
export const isOut = (h: Host) => h.status === 'refused' || h.status === 'down'

/** The time today, the day and the time before. */
export function seenAt(iso: string, now = new Date()) {
  const d = new Date(iso)
  return d.toDateString() === now.toDateString() ? formatTime(d) : `${formatDate(d, { day: 'numeric', month: 'short' })} ${formatTime(d)}`
}

/** What is known of a host: the state Mega-Debrid gives, and what this server saw of it, with the time. */
export function stateText(h: Host) {
  const s = t.downloads.header.hostState
  if (h.status === 'refused' && h.refusedAt) return s.refusedAt(seenAt(h.refusedAt))
  if (h.status === 'working' && h.servedAt) return s.workingAt(seenAt(h.servedAt))
  return s[h.status]
}

/** The quota Mega-Debrid publishes, with what this server fetched today; said unknown when it is. */
export function quotaText(h: Host) {
  const x = t.downloads.header.quota
  const perDay = h.quota && !h.quota.unlimited ? h.quota.bytes_per_day : null
  if (perDay) return x.ofDay(h.usedToday ? formatBytes(h.usedToday) : '0', formatBytes(perDay))
  const limit = h.quota ? x.unlimited : x.unknown
  return h.usedToday ? `${limit} · ${x.used(formatBytes(h.usedToday))}` : limit
}

/** This server alone has used the day's quota up. */
export const quotaSpent = (h: Host) => !!h.quota?.bytes_per_day && (h.usedToday ?? 0) >= h.quota.bytes_per_day
