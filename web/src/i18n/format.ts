import { t } from './dict'
import { getLocale } from './locale'

/*
 * The shared formatters (frontend.md §3.8): numbers, sizes, durations, dates
 * and times, all in the interface's language. Screens use these rather than
 * their own copy.
 */

const cache = new Map<string, Intl.NumberFormat | Intl.DateTimeFormat | Intl.RelativeTimeFormat | Intl.Collator | Intl.ListFormat>()
function intl<T>(kind: string, make: (l: string) => T, opts: object = {}): T {
  const key = `${kind}|${getLocale()}|${JSON.stringify(opts)}`
  if (!cache.has(key)) cache.set(key, make(getLocale()) as never)
  return cache.get(key) as T
}

/** 1 234,5 — `digits` decimals at most (0 by default). */
export const formatNumber = (n: number, digits = 0) =>
  intl('n', (l) => new Intl.NumberFormat(l, { maximumFractionDigits: digits }), { digits }).format(n)

/** 1,2 Go — decimal units; one decimal under 10. */
export function formatBytes(bytes: number) {
  const units = t.units.bytes
  let i = 0
  let v = bytes
  while (Math.abs(v) >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${formatNumber(v, v < 10 && i > 0 ? 1 : 0)} ${units[i]}`
}

/** 8,5 Mb/s — from bits per second. */
export function formatBitrate(bps: number) {
  const kbps = bps / 1000
  return kbps >= 1000 ? `${formatNumber(kbps / 1000, 1)} ${t.units.bitrate.mbps}` : `${Math.round(kbps)} ${t.units.bitrate.kbps}`
}

/** 12,5 Mo/s — a transfer rate given in megabytes per second. */
export const formatRate = (mbPerSecond: number) => t.units.rate(formatNumber(mbPerSecond, 1))

const pad = (n: number) => String(n).padStart(2, '0')

/** 42 s, 3 min 05 s, 1 h 05 min — a span of time (jobs, uploads), to the second. */
export function formatDuration(ms: number) {
  const s = Math.round(ms / 1000)
  if (s < 60) return t.units.seconds(s)
  const m = Math.floor(s / 60)
  if (m < 60) return t.units.minSec(m, pad(s % 60))
  return t.units.hourMin(Math.floor(m / 60), pad(m % 60))
}

/** 1 h 52 min, 48 min — a film's length, to the minute ('' when unknown). */
export function formatRuntime(ms?: number | null) {
  if (!ms) return ''
  const m = Math.round(ms / 60_000)
  if (m < 1) return t.units.underAMinute
  return m >= 60 ? t.units.hourMin(Math.floor(m / 60), pad(m % 60)) : t.units.minutes(m)
}

/** Time left, one form everywhere: « 1 h 56 min restantes », « 34 min restantes ». */
export const formatLeft = (minutes: number) => t.units.left(formatRuntime(Math.max(1, minutes) * 60_000), Math.max(1, minutes))

/** 3 j 4 h, 2 h 10 min, 5 min — how long something has been up. */
export function formatUptime(ms: number) {
  const m = Math.floor(ms / 60_000)
  const d = Math.floor(m / 1440)
  const h = Math.floor((m % 1440) / 60)
  if (d > 0) return t.units.dayHour(d, h)
  if (h > 0) return t.units.hourMin(h, String(m % 60))
  return t.units.minutes(Math.max(1, m))
}

/** 1:02:03, 4:05 — a position in a video (the same in every language). */
export function formatClock(seconds: number) {
  const s = Math.max(0, Math.floor(seconds))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  return h ? `${h}:${pad(m)}:${pad(s % 60)}` : `${m}:${pad(s % 60)}`
}

type When = string | number | Date

/** 04:54:17 — a moment to the second (a play's timeline). */
export function formatInstant(when: When) {
  const f = intl('ts', (l) => new Intl.DateTimeFormat(l, { hour: '2-digit', minute: '2-digit', second: '2-digit' }))
  return f.format(new Date(when))
}

/** « 20 h 45 », « 8:45 PM » — the time of day. */
export function formatTime(when: When) {
  const f = intl('t', (l) => new Intl.DateTimeFormat(l, { hour: '2-digit', minute: '2-digit' }))
  return t.units.timeOfDay(f.format(new Date(when)))
}

/**
 * A date, in the given Intl form; by default « 6 novembre 2026 ».
 * Examples: { weekday: 'long', day: 'numeric', month: 'long' } → « vendredi 6 novembre ».
 */
export function formatDate(when: When, opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'long', year: 'numeric' }) {
  return intl('d', (l) => new Intl.DateTimeFormat(l, opts), opts).format(new Date(when))
}

/** « à l’instant », « il y a 3 minutes », « hier », « dans 2 heures »; `never` when there is no date. */
export function formatRelative(when: When | null | undefined) {
  if (when === null || when === undefined || when === '') return t.common.never
  const s = (new Date(when).getTime() - Date.now()) / 1000
  const a = Math.abs(s)
  if (a < 60) return t.units.justNow
  const rtf = intl('r', (l) => new Intl.RelativeTimeFormat(l, { numeric: 'auto' }))
  if (a < 3600) return rtf.format(Math.round(s / 60), 'minute')
  if (a < 86400) return rtf.format(Math.round(s / 3600), 'hour')
  if (a < 604800) return rtf.format(Math.round(s / 86400), 'day')
  if (a < 2_629_800) return rtf.format(Math.round(s / 604800), 'week')
  if (a < 31_557_600) return rtf.format(Math.round(s / 2_629_800), 'month')
  return rtf.format(Math.round(s / 31_557_600), 'year')
}

/** « A, B et C » — a list said in the interface's language. */
export const formatList = (items: string[], type: 'conjunction' | 'disjunction' = 'conjunction') =>
  intl('l', (l) => new Intl.ListFormat(l, { type }), { type }).format(items)

/** Sorts names the way the interface's language does (accents, case): `list.sort(compareText)`. */
export const compareText = (a: string, b: string) => intl('c', (l) => new Intl.Collator(l, { sensitivity: 'base', numeric: true })).compare(a, b)

/**
 * A title as French typesetting wants it: the space before « : ; ! ? » and
 * inside « » is a narrow no-break one, so a line never starts with « : ».
 * Titles written without that space (« Mission: Impossible ») stay as they are.
 */
export const typesetTitle = (title: string) => title.replace(/ ([:;!?»])/g, ' $1').replace(/« /g, '« ')
