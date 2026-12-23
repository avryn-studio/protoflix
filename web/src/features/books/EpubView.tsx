import { useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { api } from '../../lib/api'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'
import { booksApi } from './data'
import { frameSettings, percentAt } from './look'
import type { FrameSettings } from './look'
import type { Box, Passage, Target, ViewProps } from './view'
import { noteText, wordsFrom } from './noteText'
import { Opening } from './Opening'
import styles from './Reader.module.css'

/*
 * An EPUB, in its closed frame (ADR 0073). The frame has an origin of its own, no
 * network and no session: this side fetches the chapters, cleaned by the server, and
 * hands them over through a port. What comes back is data from a stranger's page:
 * numbers are checked, addresses are shown before they open.
 */

type Chapter = { html: string; styles: string[]; resources: number[]; body_class?: string; language?: string; direction?: string; width?: number; height?: number; length: number }
type Ready = Chapter & { files: { id: number; type: string; data: ArrayBuffer }[] }

const KEPT = 4
/** What the frame takes to come up, or to lay a chapter out once it has it: past it, it will not. */
export const FRAME_WAIT = 20_000
const int = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? Math.floor(v) : 0)

const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0)
const passage = (v: unknown): Passage => {
  const p = (v ?? {}) as Record<string, unknown>
  return { offset: int(p.offset), length: int(p.length), text: typeof p.text === 'string' ? p.text.slice(0, 4000) : '' }
}

export function EpubView({ ref, book, file, content, look, notes, start, onShown, onEnd, onTap, onKey, onLink, onExternal, onSelect, onMark, onFootnote, onPicture, onBright, auto }: ViewProps) {
  const frame = useRef<HTMLIFrameElement>(null)
  const room = useRef<HTMLDivElement>(null)
  const port = useRef<MessagePort | null>(null)
  const kept = useRef(new Map<number, Promise<Ready>>())
  const at = useRef<{ chapter: number; run: number }>({ chapter: -1, run: 0 })
  const [chapter, setChapter] = useState(-1)
  const [state, setState] = useState<'loading' | 'shown' | 'failed'>('loading')
  const [width, setWidth] = useState(0)
  const failed = useRef<Target>(start)
  /** Counts the chapters laid out: each needs its highlights. */
  const [laid, setLaid] = useState(0)
  const asked = useRef<((l: Passage[]) => void) | null>(null)
  const [attempt, setAttempt] = useState(0)
  const waiting = useRef(0)
  const marks = useRef<{ found: unknown[]; current: unknown }>({ found: [], current: null })
  const base = booksApi.fileUrl(book.id, file.id)
  const chapters = content.lengths.length

  const tell = (m: unknown) => port.current?.postMessage(m)

  // The frame owes an answer: without one the reader would stay on « opening » for ever (audit 2026-12).
  const heard = useCallback(() => clearTimeout(waiting.current), [])
  const broken = useCallback(() => {
    heard()
    at.current.run++
    at.current.chapter = -1
    setState('failed')
  }, [heard])
  const expect = useCallback(() => {
    heard()
    waiting.current = window.setTimeout(broken, FRAME_WAIT)
  }, [heard, broken])

  const fetchChapter = useCallback(
    (n: number) => {
      const have = kept.current.get(n)
      if (have) return have
      const job = api<Chapter>(`${base}/chapters/${n}`).then(async (c) => {
        const files = await Promise.all(
          c.resources.map(async (id) => {
            const res = await fetch(`${base}/resources/${id}`, { credentials: 'include' })
            // A picture missing from the book leaves its place empty.
            return res.ok ? { id, type: res.headers.get('Content-Type') ?? '', data: await res.arrayBuffer() } : null
          }),
        )
        return { ...c, files: files.filter((x) => x !== null) }
      })
      kept.current.set(n, job)
      job.catch(() => kept.current.delete(n))
      for (const old of kept.current.keys()) {
        if (kept.current.size <= KEPT) break
        if (old !== n && old !== at.current.chapter) kept.current.delete(old)
      }
      return job
    },
    [base],
  )

  // Read alone, without its pictures: a hand running along the book passes many.
  const words = useRef(new Map<number, Promise<HTMLElement>>())
  const wordsAt = useCallback(
    (to: Target) => {
      const n = Math.min(Math.max(0, to.place), chapters - 1)
      let job = words.current.get(n)
      if (!job) {
        job = (kept.current.get(n) ?? api<Chapter>(`${base}/chapters/${n}`)).then((c) => new DOMParser().parseFromString(c.html, 'text/html').body)
        words.current.set(n, job)
        job.catch(() => words.current.delete(n))
        for (const old of words.current.keys()) {
          if (words.current.size <= 12) break
          words.current.delete(old)
        }
      }
      return job.then((body) => wordsFrom(body, to.offset ?? 0))
    },
    [base, chapters],
  )

  const load = useCallback(
    (to: Target) => {
      const n = Math.min(Math.max(0, to.place), chapters - 1)
      const run = ++at.current.run
      failed.current = to
      if (n === at.current.chapter) {
        tell({ type: 'go', at: { offset: to.offset, anchor: to.anchor, end: to.end } })
        return
      }
      // A chapter near at hand shows at once: no flicker of a waiting sign.
      const wait = setTimeout(() => at.current.run === run && setState('loading'), 200)
      fetchChapter(n)
        .then((c) => {
          if (at.current.run !== run) return
          const from = to.turn ?? 0
          at.current.chapter = n
          setChapter(n)
          marks.current = { found: [], current: null }
          expect()
          tell({
            type: 'show',
            chapter: { html: c.html, styles: c.styles, resources: c.files, body_class: c.body_class, language: c.language || book.language, direction: c.direction || (content.rtl ? 'rtl' : ''), width: c.width ?? 0, height: c.height ?? 0, fixed: content.fixed, from, first: n === 0, last: n === chapters - 1, at: { offset: to.offset, anchor: to.anchor, end: to.end } },
          })
          // The next one is fetched while this one is read.
          if (n + 1 < chapters) void fetchChapter(n + 1).catch(() => {})
        })
        .catch(() => at.current.run === run && setState('failed'))
        .finally(() => clearTimeout(wait))
    },
    [book.language, chapters, content.fixed, content.rtl, fetchChapter, expect],
  )

  const { settings, frame: frameWidth } = frameSettings(look, width, t.books.reader.nextChapter, chapter < chapters - 1, auto)
  const settingsKey = JSON.stringify(settings)

  // The handlers of now, for a port that lives as long as the frame.
  const now = { load, onBright, onSelect, onMark, onFootnote, onPicture, onShown, onEnd, onTap, onKey, onLink, onExternal, settings, start }
  const live = useRef(now)
  useEffect(() => {
    live.current = now
  })

  useEffect(() => {
    const el = room.current
    if (!el) return
    const measure = () => setWidth(el.clientWidth)
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const framed = width > 0
  useEffect(() => {
    if (framed) expect()
    return heard
  }, [framed, attempt, expect, heard])

  useEffect(() => {
    const hear = (m: MessageEvent) => {
      const d = m.data as { type?: unknown; [k: string]: unknown }
      const l = live.current
      const chapterNow = at.current.chapter
      switch (d?.type) {
        case 'ready':
          heard()
          at.current.chapter = -1
          tell({ type: 'settings', settings: l.settings })
          l.load(l.start)
          break
        case 'shown':
          heard()
          setState('shown')
          setLaid((x) => x + 1)
          break
        case 'failed':
          broken()
          break
        case 'place': {
          const offset = int(d.offset)
          const last = chapterNow === chapters - 1
          const end = last && d.end === true
          l.onShown({
            place: chapterNow,
            offset,
            until: Math.max(offset + 1, int(d.until)),
            percent: end ? 1 : percentAt(content.lengths, chapterNow, offset),
            page: int(d.page),
            pages: Math.max(1, int(d.pages)),
            end,
            text: typeof d.text === 'string' ? d.text.slice(0, 120) : '',
          })
          break
        }
        case 'edge':
          if (d.by === 1) {
            if (chapterNow < chapters - 1) l.load({ place: chapterNow + 1, offset: 0, turn: 1 })
            else l.onEnd()
          } else if (chapterNow > 0) l.load({ place: chapterNow - 1, end: true, turn: -1 })
          break
        case 'link':
          if (int(d.chapter) < chapters) {
            l.onLink()
            l.load({ place: int(d.chapter), anchor: typeof d.anchor === 'string' ? d.anchor : '' })
          }
          break
        case 'note': {
          const n = int(d.chapter)
          const anchor = typeof d.anchor === 'string' ? d.anchor : ''
          const to = { place: n, anchor }
          const follow = () => {
            l.onLink()
            l.load(to)
          }
          if (n >= chapters) break
          fetchChapter(n).then((c) => {
            const text = noteText(c.html, anchor)
            if (text) l.onFootnote(text, to, boxed(d.box))
            else follow()
          }, follow)
          break
        }
        case 'selection':
          l.onSelect(int(d.length) > 0 ? { ...passage(d), box: boxed(d.box) } : null)
          break
        case 'mark':
          if (typeof d.id === 'string') l.onMark(d.id, boxed(d.box))
          break
        case 'bright':
          l.onBright(Math.min(1, Math.max(-1, num(d.by))))
          break
        case 'picture':
          void kept.current.get(chapterNow)?.then((c) => {
            const f = c.files.find((x) => x.id === d.id)
            if (f) l.onPicture(new Blob([f.data], { type: f.type }), typeof d.alt === 'string' ? d.alt.slice(0, 500) : '')
          })
          break
        case 'sentences':
          asked.current?.(Array.isArray(d.list) ? d.list.slice(0, 20_000).map(passage).filter((p) => p.length > 0 && p.text) : [])
          asked.current = null
          break
        case 'external':
          if (typeof d.url === 'string') l.onExternal(d.url)
          break
        case 'tap':
          l.onTap()
          break
        case 'key':
          if (typeof d.key === 'string') l.onKey(d.key, d.ctrl === true)
          break
      }
    }
    // Measured in the frame: said again in the window.
    const boxed = (v: unknown): Box => {
      const b = (v ?? {}) as Record<string, unknown>
      const f = frame.current?.getBoundingClientRect()
      return { left: num(b.left) + (f?.left ?? 0), top: num(b.top) + (f?.top ?? 0), width: Math.max(0, num(b.width)), height: Math.max(0, num(b.height)) }
    }
    const greet = (e: MessageEvent) => {
      if (!frame.current || e.source !== frame.current.contentWindow || (e.data as { type?: unknown } | null)?.type !== 'pf-frame') return
      const channel = new MessageChannel()
      port.current?.close()
      port.current = channel.port1
      channel.port1.onmessage = hear
      // Its origin is opaque: it can only be named by « * ». The port goes to that window alone.
      frame.current.contentWindow?.postMessage({ type: 'pf-port' }, '*', [channel.port2])
    }
    window.addEventListener('message', greet)
    return () => {
      window.removeEventListener('message', greet)
      port.current?.close()
      port.current = null
    }
  }, [chapters, content.lengths, heard, broken, fetchChapter])

  useEffect(() => {
    if (width > 0) tell({ type: 'settings', settings: JSON.parse(settingsKey) as FrameSettings })
  }, [settingsKey, width])

  useEffect(() => {
    if (laid) tell({ type: 'marks', marks: notes.filter((m) => m.place === at.current.chapter).map((m) => ({ id: m.id, offset: m.offset, length: m.length, color: m.color, noted: m.note !== '' })) })
  }, [notes, laid])

  // A frame that never came up is made again; one that did is asked again.
  const retry = () => {
    if (port.current) load(failed.current)
    else {
      setState('loading')
      setAttempt((n) => n + 1)
    }
  }

  useImperativeHandle(
    ref,
    () => ({
      step: (by, line) => tell({ type: 'step', by, line }),
      peek: (to) => wordsAt(to),
      go: load,
      search: (q, signal) => booksApi.search(book.id, file.id, q, signal),
      highlight: (hits, current) => {
        const n = current?.chapter ?? at.current.chapter
        const m = { type: 'highlight', found: hits.filter((h) => h.chapter === n).slice(0, 200), current }
        if (current && n !== at.current.chapter) {
          load({ place: n, offset: current.offset })
          // Once the chapter is there: the port keeps the order of what it is told.
          void fetchChapter(n).then(() => setTimeout(() => tell(m), 0))
        } else {
          if (current) load({ place: n, offset: current.offset })
          tell(m)
        }
      },
      sentences: () =>
        new Promise((done) => {
          asked.current?.([])
          asked.current = done
          setTimeout(() => done([]), 4000)
          tell({ type: 'sentences' })
        }),
      speak: (p) => tell({ type: 'speak', passage: p }),
      unselect: () => tell({ type: 'unselect' }),
      focus: () => {
        frame.current?.focus()
        tell({ type: 'focus' })
      },
    }),
    [load, wordsAt, fetchChapter, book.id, file.id],
  )

  return (
    <div ref={room} className={styles.room}>
      {framed && (
        <iframe
          key={attempt}
          ref={frame}
          className={styles.frame}
          style={{ width: frameWidth }}
          src="/api/v1/books/frames/epub"
          sandbox="allow-scripts"
          title={t.books.reader.text(book.title)}
          data-state={state}
        />
      )}
      {state === 'loading' && (
        <Opening id={book.id} />
      )}
      {state === 'failed' && (
        <div className={styles.waiting} role="alert">
          <p>{t.books.reader.failed}</p>
          <Button variant="contrast" onClick={retry}>
            {t.books.retry}
          </Button>
        </div>
      )}
    </div>
  )
}
