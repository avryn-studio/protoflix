import { useCallback, useEffect, useRef } from 'react'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { booksApi, percentText, refreshBooks } from './data'
import type { Book, BookFile, BookProgress } from './data'
import { follows } from './view'
import type { Shown } from './view'

/**
 * Keeps where one stands on the server, so any device resumes there: a moment after the
 * last page turned, and as the page goes away. Coming back to a tab left open while the
 * book went on elsewhere, the other place is offered, never imposed. And a page left
 * behind never takes the others back with it: the server refuses, the reader is asked,
 * and reading on from here is the answer that stays.
 */
export function useProgress(book: Book, file: BookFile, go: (to: BookProgress) => void) {
  const last = useRef<Shown | null>(null)
  const sent = useRef('')
  const known = useRef(book.progress?.updated_at ?? '')
  const busy = useRef(false)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const touched = useRef(false)
  const done = useRef(false)
  const again = useRef(() => {})
  const goTo = useRef(go)
  useEffect(() => {
    goTo.current = go
  })

  const body = useCallback(() => {
    const s = last.current
    return s && touched.current ? { file_id: file.id, place: s.place, offset: s.offset, percent: s.percent, finished: done.current } : null
  }, [file.id])

  const offer = useCallback(
    (p: BookProgress) => {
      known.current = p.updated_at
      const here = p.file_id === file.id && p.place === last.current?.place && p.offset === last.current.offset
      if (!here) toast(t.books.reader.elsewhere(percentText(p.percent)), { ms: 9000, action: { label: t.books.reader.goThere, run: () => goTo.current(p) } })
    },
    [file.id],
  )

  const save = useCallback(() => {
    clearTimeout(timer.current)
    // One at a time: each says the date of the one before.
    if (busy.current) return void (timer.current = setTimeout(() => again.current(), 300))
    const b = body()
    const key = JSON.stringify(b)
    if (!b || key === sent.current) return
    sent.current = key
    busy.current = true
    booksApi
      .saveProgress(book.id, b, known.current)
      .then((p) => {
        known.current = p.updated_at
      })
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.code === 'book_further' && e.body.progress) return offer(e.body.progress as BookProgress)
        sent.current = ''
        toast(t.books.reader.notSaved)
      })
      .finally(() => {
        busy.current = false
      })
  }, [body, book.id, offer])
  useEffect(() => {
    again.current = save
  })

  useEffect(() => {
    const leave = () => {
      const b = body()
      const key = JSON.stringify(b)
      if (!b || key === sent.current) return
      sent.current = key
      booksApi.saveProgressLeaving(book.id, b, known.current)
    }
    const look = () => {
      if (document.visibilityState === 'hidden') return leave()
      booksApi
        .get(book.id)
        .then(({ progress: p }) => {
          if (p && p.updated_at > known.current) offer(p)
        })
        .catch(() => {})
    }
    document.addEventListener('visibilitychange', look)
    window.addEventListener('pagehide', leave)
    return () => {
      document.removeEventListener('visibilitychange', look)
      window.removeEventListener('pagehide', leave)
      clearTimeout(timer.current)
      leave()
      // The pages behind say where one stands: read again, once the last place is written.
      setTimeout(refreshBooks, 400)
    }
  }, [body, book.id, offer])

  /** Opening a book moves nothing: only what comes after the first page shown is kept. */
  const keep = useCallback(
    (s: Shown) => {
      const before = last.current
      last.current = s
      if (!before) return
      if (before.place === s.place && before.offset === s.offset && before.end === s.end) return
      touched.current = true
      // The last page seen through a search or the slider is not the book read.
      done.current = s.end && (follows(before, s) || (done.current && before.end))
      clearTimeout(timer.current)
      timer.current = setTimeout(save, 1200)
    },
    [save],
  )

  /** One went past the last page. */
  const finish = useCallback(() => {
    touched.current = done.current = true
    save()
  }, [save])
  return { keep, finish }
}
