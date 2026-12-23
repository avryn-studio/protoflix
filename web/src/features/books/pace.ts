import { useCallback, useRef, useState } from 'react'
import type { Shown } from './view'

/*
 * How fast one reads, in letters a minute: learnt from the pages turned, kept on this
 * device, never sent. It says how long the chapter and the book still take.
 */

const KEY = 'protoflix.books.pace' // i18n-ignore: storage key
export const usualPace = 1150
const bounds = { min: 300, max: 4000 }

/** The pace once this page is turned. Leafing through or a long pause teaches nothing. */
export function learn(pace: number, before: Shown, s: Shown, ms: number) {
  const letters = before.until - before.offset
  const next = (s.place === before.place && s.offset >= before.until - 2 && s.offset <= before.until + 2) || (s.place === before.place + 1 && s.offset === 0 && before.page >= before.pages - 1)
  if (!next || letters < 250 || ms < 4000) return pace
  const seen = letters / (ms / 60_000)
  if (seen < bounds.min || seen > bounds.max) return pace
  return Math.round(pace * 0.85 + seen * 0.15)
}

/** Minutes left in the chapter and in the book. */
export function minutesLeft(lengths: number[], s: Shown, pace: number) {
  const chapter = Math.max(0, (lengths[s.place] ?? 0) - s.offset)
  const after = lengths.slice(s.place + 1).reduce((a, b) => a + b, 0)
  return { chapter: s.end ? 0 : chapter / pace, book: s.end ? 0 : (chapter + after) / pace }
}

export function usePace() {
  const [pace, setPace] = useState(() => {
    try {
      const n = Number(localStorage.getItem(KEY))
      return n >= bounds.min && n <= bounds.max ? n : usualPace
    } catch {
      return usualPace
    }
  })
  const last = useRef<{ s: Shown; at: number } | null>(null)
  const seen = useCallback((s: Shown) => {
    const before = last.current
    const at = Date.now()
    if (before && before.s.place === s.place && before.s.offset === s.offset && before.s.until === s.until) return
    last.current = { s, at }
    if (!before) return
    setPace((p) => {
      const n = learn(p, before.s, s, at - before.at)
      if (n !== p) {
        try {
          localStorage.setItem(KEY, String(n))
        } catch {
          // private browsing: known for this visit only
        }
      }
      return n
    })
  }, [])
  return { pace, seen }
}
