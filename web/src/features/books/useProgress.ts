import { useCallback, useEffect, useRef } from 'react'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { booksApi, percentText, refreshBooks } from './data'
import type { Book, BookFile } from './data'
import { follows } from './view'
import type { Shown, Target } from './view'

/**
 * Keeps where one stands on the server, so any device resumes there: a moment after the
 * last page turned, and as the page goes away. Coming back to a tab left open while the
 * book went on elsewhere, the other place is offered, never imposed.
 */
export function useProgress(book: Book, file: BookFile, go: (to: Target) => void) {
  const last = useRef<Shown | null>(null)
  const sent = useRef('')
  const known = useRef(book.progress?.updated_at ?? '')
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const touched = useRef(false)
  const done = useRef(false)
  const goTo = useRef(go)
  useEffect(() => {
    goTo.current = go
  })

  const body = useCallback(() => {
    const s = last.current
    return s && touched.current ? { file_id: file.id, place: s.place, offset: s.offset, percent: s.percent, finished: done.current } : null
  }, [file.id])

  const save = useCallback(() => {
    clearTimeout(timer.current)
    const b = body()
    const key = JSON.stringify(b)
    if (!b || key === sent.current) return
    sent.current = key
    booksApi
      .saveProgress(book.id, b)
      .then((p) => {
        known.current = p.updated_at
      })
      .catch(() => {
        sent.current = ''
        toast(t.books.reader.notSaved)
      })
  }, [body, book.id])

  useEffect(() => {
    const leave = () => {
      const b = body()
      const key = JSON.stringify(b)
      if (!b || key === sent.current) return
      sent.current = key
      booksApi.saveProgressLeaving(book.id, b)
    }
    const look = () => {
      if (document.visibilityState === 'hidden') return leave()
      booksApi
        .get(book.id)
        .then(({ progress: p }) => {
          if (!p || p.updated_at <= known.current) return
          known.current = p.updated_at
          if (p.file_id !== file.id || (p.place === last.current?.place && p.offset === last.current.offset)) return
          toast(t.books.reader.elsewhere(percentText(p.percent)), { ms: 9000, action: { label: t.books.reader.goThere, run: () => goTo.current({ place: p.place, offset: p.offset }) } })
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
  }, [body, book.id, file.id])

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
