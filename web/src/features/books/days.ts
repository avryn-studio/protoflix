import type { BookTime } from './data'

/* The days one read: said by the clock of the reader, kept by the server. */

type Day = BookTime['days'][number]

/** YYYY-MM-DD, here. */
export const dayOf = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

const back = (from: Date, n: number) => new Date(from.getFullYear(), from.getMonth(), from.getDate() - n, 12)

/** The last seven days, today at the end. */
export function week(days: Day[], today: Date) {
  const read = new Map(days.map((d) => [d.day, d.seconds]))
  return Array.from({ length: 7 }, (_, i) => {
    const date = back(today, 6 - i)
    return { date, seconds: read.get(dayOf(date)) ?? 0 }
  })
}

/** Days in a row that count: the goal reached or, without one, a minute read. Today breaks nothing yet. */
export function streak(days: Day[], goal: number, today: Date) {
  const enough = goal ? goal * 60 : 60
  const good = new Set(days.filter((d) => d.seconds >= enough).map((d) => d.day))
  let n = 0
  for (let i = good.has(dayOf(today)) ? 0 : 1; good.has(dayOf(back(today, i))); i++) n++
  return n
}

/** A page left open is not read for ever: what counts between two signs of the reader. */
export const LONGEST = 5 * 60_000
export const spent = (from: number, to: number) => Math.min(LONGEST, Math.max(0, to - from))
