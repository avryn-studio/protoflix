import { useCallback, useEffect, useRef } from 'react'
import { toast } from '../../design/primitives/toast'
import { useResource } from '../../api/store'
import { t } from '../../i18n'
import { booksApi, timeResource } from './data'
import { dayOf, spent } from './days'

/**
 * Counts the time spent on the pages while they are on the screen, and says it to the
 * server a minute at a time, and on leaving. The goal of the day is greeted once.
 */
export function useTime(book: string) {
  const mark = useRef(0) // when the reader last gave a sign; 0: away
  const ms = useRef(0) // not said yet
  const today = useRef(-1) // seconds read today, those of before included
  const goal = useRef(0)
  const time = useResource(timeResource).data
  useEffect(() => {
    if (!time || today.current >= 0) return
    today.current = time.days.find((d) => d.day === dayOf(new Date()))?.seconds ?? 0
    goal.current = time.goal * 60
  }, [time])

  const flush = useCallback(() => {
    const seconds = Math.min(3600, Math.floor(ms.current / 1000))
    if (seconds < 5) return
    ms.current -= seconds * 1000
    if (today.current >= 0) {
      const before = today.current
      today.current += seconds
      if (goal.current && before < goal.current && today.current >= goal.current) toast(t.books.reader.goalReached(goal.current / 60), { ms: 5000 })
    }
    booksApi.addTime(book, { day: dayOf(new Date()), seconds }).catch(() => {
      ms.current += seconds * 1000 // said with the next ones
    })
  }, [book])

  /** A page shown, a sentence said: someone is there. */
  const sign = useCallback(() => {
    const now = Date.now()
    if (document.visibilityState === 'visible') {
      if (mark.current) ms.current += spent(mark.current, now)
      mark.current = now
    }
    if (ms.current >= 60_000) flush()
  }, [flush])

  useEffect(() => {
    const leave = () => {
      if (mark.current) ms.current += spent(mark.current, Date.now())
      mark.current = 0
      flush()
    }
    const look = () => {
      if (document.visibilityState === 'hidden') leave()
      else mark.current = Date.now()
    }
    document.addEventListener('visibilitychange', look)
    window.addEventListener('pagehide', leave)
    return () => {
      document.removeEventListener('visibilitychange', look)
      window.removeEventListener('pagehide', leave)
      leave()
    }
  }, [flush])
  return sign
}
