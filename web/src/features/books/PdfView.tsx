import { useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'
import { booksApi } from './data'
import type { Content, Hit, TocEntry } from './data'
import { isDark, papers, zooms } from './look'
import { FRAME_WAIT } from './EpubView'
import { Opening } from './Opening'
import { pdfAid, pdfLibrary } from './pdfjs'
import type { Target, ViewHandle, ViewProps } from './view'
import styles from './Reader.module.css'

/*
 * A PDF, in its closed frame (ADR 0073). PDF.js runs in there, without session nor
 * network: this side fetches the library, then the file piece by piece as it is asked
 * for. What comes back is data from a stranger's page: every number is checked.
 */

/** Smaller than this, the file is handed over whole. */
const WHOLE = 1 << 20
const PIECE = 1 << 16 // neighbours are asked for in one go; a scan of 400 pages has its 400 page entries far apart
/** The most one answer may ask for. */
const MOST = 64 << 20

const int = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? Math.floor(v) : 0)
const str = (v: unknown, most: number) => (typeof v === 'string' ? v.slice(0, most) : '')

const entries = (v: unknown, pages: number, depth = 0): TocEntry[] =>
  Array.isArray(v) && depth < 8
    ? v.slice(0, 2000).map((x) => {
        const e = (x ?? {}) as Record<string, unknown>
        const page = typeof e.chapter === 'number' && e.chapter >= 0 && e.chapter < pages ? int(e.chapter) : -1
        return { title: str(e.title, 300), chapter: page, offset: 0, children: entries(e.children, pages, depth + 1) }
      })
    : []

const found = (v: unknown, pages: number): Hit[] =>
  (Array.isArray(v) ? v.slice(0, 200) : [])
    .map((x) => {
      const h = (x ?? {}) as Record<string, unknown>
      return { chapter: int(h.chapter), offset: int(h.offset), length: int(h.length), before: str(h.before, 200), match: str(h.match, 400), after: str(h.after, 200) }
    })
    .filter((h) => h.chapter < pages && h.length > 0)

async function bytes(url: string, signal: AbortSignal, range?: [number, number]) {
  for (let tries = 0; ; tries++) {
    try {
      const res = await fetch(url, { credentials: 'include', signal, headers: range ? { Range: `bytes=${range[0]}-${range[1] - 1}` } : undefined })
      if (!res.ok) throw new Error(String(res.status))
      const data = await res.arrayBuffer()
      if (range && data.byteLength !== range[1] - range[0]) {
        // A server that gives the whole of it: what was asked for is in there.
        if (res.status !== 200 || data.byteLength < range[1]) throw new Error('short') // i18n-ignore: never shown
        return data.slice(range[0], range[1])
      }
      return data
    } catch (e) {
      if (signal.aborted || tries >= 2) throw e
      await new Promise((done) => setTimeout(done, 600 * (tries + 1)))
    }
  }
}

export function PdfView({ ref, book, file, look, start, onShown, onEnd, onTap, onKey, onLink, onExternal, onBright, onZoom, onOpened }: ViewProps & { onOpened: (o: { toc: Content['toc']; pages: number }) => void }) {
  const tr = t.books.reader
  const frame = useRef<HTMLIFrameElement>(null)
  const port = useRef<MessagePort | null>(null)
  const [state, setState] = useState<'loading' | 'shown' | 'failed'>('loading')
  const [lock, setLock] = useState<'asked' | 'wrong' | 'said' | null>(null)
  const [attempt, setAttempt] = useState(0)
  const waiting = useRef(0)
  const stand = useRef<Target>(start)
  const pages = useRef(0)
  const opened = useRef(false)
  const looking = useRef({ id: 0, done: null as ((r: Awaited<ReturnType<ViewHandle['search']>>) => void) | null })
  const url = booksApi.fileUrl(book.id, file.id)
  const size = file.size_bytes
  const wantsCover = !book.cover_url && book.can_edit

  const tell = (m: unknown, move: Transferable[] = []) => port.current?.postMessage(m, move)
  const heard = useCallback(() => clearTimeout(waiting.current), [])
  const broken = useCallback(() => {
    heard()
    setLock(null)
    setState('failed')
  }, [heard])
  const expect = useCallback(() => {
    heard()
    waiting.current = window.setTimeout(broken, FRAME_WAIT)
  }, [heard, broken])

  const p = papers[look.theme]
  const settings = {
    paper: p.paper,
    ink: p.ink,
    soft: p.soft,
    accent: p.accent,
    dark: isDark(look.theme),
    // Sepia and sage are the paper itself; on a dark one the pages stay white, unless asked.
    tint: !look.invert && (look.theme === 'sepia' || look.theme === 'sage'),
    invert: look.invert,
    fit: look.fit,
    zoom: look.zoom,
    spread: look.spread,
    turn: look.turn,
    oneHand: look.oneHand,
    pageLabel: tr.page(0).replace('0', '%'),
    linkLabel: tr.bookLink,
  }
  const settingsKey = JSON.stringify(settings)

  const now = { onShown, onEnd, onTap, onKey, onLink, onExternal, onBright, onZoom, onOpened, settings }
  const live = useRef(now)
  useEffect(() => {
    live.current = now
  })
  useEffect(() => tell({ type: 'settings', settings: JSON.parse(settingsKey) as typeof settings }), [settingsKey])

  useEffect(() => {
    const stop = new AbortController()
    opened.current = false
    expect()

    const open = async () => {
      const [library, worker, data] = await Promise.all([bytes(pdfLibrary.library, stop.signal), bytes(pdfLibrary.worker, stop.signal), size <= WHOLE ? bytes(url, stop.signal) : bytes(url, stop.signal, [0, PIECE])])
      expect()
      tell({ type: 'open', library, worker, at: stand.current.place, ...(size <= WHOLE ? { data } : { first: data, length: size, piece: PIECE }) }, [library, worker, data])
    }

    const hear = (m: MessageEvent) => {
      const d = m.data as { type?: unknown; [k: string]: unknown }
      const l = live.current
      switch (d?.type) {
        case 'ready':
          expect()
          tell({ type: 'settings', settings: l.settings })
          open().catch(() => stop.signal.aborted || broken())
          break
        case 'want': {
          const begin = int(d.begin)
          const end = Math.min(int(d.end), size)
          if (end <= begin || end - begin > MOST) return broken()
          if (!opened.current) expect()
          bytes(url, stop.signal, [begin, end]).then(
            (data) => tell({ type: 'piece', begin, data }, [data]),
            () => stop.signal.aborted || broken(),
          )
          break
        }
        case 'aid': {
          const name = str(d.name, 100)
          const at = pdfAid(name)
          const none = () => tell({ type: 'aid', name, data: null })
          if (at) bytes(at, stop.signal).then((data) => tell({ type: 'aid', name, data }, [data]), none)
          else none()
          break
        }
        case 'password':
          heard()
          setLock(d.wrong === true ? 'wrong' : 'asked')
          break
        case 'opened':
          expect()
          setLock(null)
          pages.current = Math.max(1, int(d.pages))
          l.onOpened({ toc: [], pages: pages.current })
          break
        case 'shown':
          heard()
          opened.current = true
          setState('shown')
          if (wantsCover) tell({ type: 'cover' })
          break
        case 'toc':
          l.onOpened({ toc: entries(d.toc, pages.current), pages: pages.current })
          break
        case 'cover':
          // The first page stands for the book from now on, on every screen.
          if (wantsCover && d.data instanceof ArrayBuffer) booksApi.setCover(book.id, new Blob([d.data], { type: 'image/jpeg' }), 'page').catch(() => {})
          break
        case 'place': {
          const last = pages.current - 1
          const place = Math.min(int(d.first), last)
          const through = Math.min(Math.max(place, int(d.last)), last)
          const end = through >= last
          stand.current = { place }
          l.onShown({ place, through, offset: 0, until: 1, percent: end ? 1 : place / last, page: 0, pages: 1, end, text: '' })
          break
        }
        case 'zoom':
          if (d.whole === true) l.onZoom('page')
          else if (typeof d.zoom === 'number' && d.zoom >= zooms.min && d.zoom <= zooms.max) l.onZoom(d.zoom)
          break
        case 'hits':
          if (int(d.id) !== looking.current.id) break
          looking.current.done?.({ hits: found(d.hits, pages.current), more: d.more === true, noText: d.noText === true })
          looking.current.done = null
          break
        case 'edge':
          l.onEnd()
          break
        case 'link':
          l.onLink()
          break
        case 'external':
          if (typeof d.url === 'string') l.onExternal(d.url)
          break
        case 'bright':
          if (typeof d.by === 'number' && Number.isFinite(d.by)) l.onBright(Math.min(1, Math.max(-1, d.by)))
          break
        case 'tap':
          l.onTap()
          break
        case 'key':
          if (typeof d.key === 'string') l.onKey(d.key, d.ctrl === true)
          break
        case 'failed':
          broken()
          break
      }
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
      stop.abort()
      heard()
      window.removeEventListener('message', greet)
      port.current?.close()
      port.current = null
    }
  }, [attempt, url, size, book.id, wantsCover, expect, heard, broken])

  useImperativeHandle(
    ref,
    () => ({
      step: (by, line) => tell({ type: 'step', by, line }),
      go: (to) => tell({ type: 'go', at: to.place }),
      zoom: (by) => tell({ type: 'zoom', by }),
      peek: () => Promise.resolve(''),
      search: (q, signal) =>
        new Promise((done, fail) => {
          const id = looking.current.id + 1
          looking.current = { id, done }
          signal.addEventListener('abort', () => {
            if (looking.current.id === id) tell({ type: 'search', id: 0, q: '' })
            fail(signal.reason as Error)
          })
          tell({ type: 'search', id, q })
        }),
      highlight: (hits, current) => {
        if (current) tell({ type: 'go', at: current.chapter })
        tell({ type: 'highlight', found: hits, current })
      },
      sentences: () => Promise.resolve([]),
      speak: () => {},
      unselect: () => tell({ type: 'unselect' }),
      focus: () => {
        frame.current?.focus()
        tell({ type: 'focus' })
      },
    }),
    [],
  )

  const unlock = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const value = String(new FormData(e.currentTarget).get('pdf') ?? '')
    if (!value) return
    setLock('said')
    expect()
    tell({ type: 'password', value })
  }

  return (
    <div className={`${styles.room} ${styles.whole}`}>
      <iframe key={attempt} ref={frame} className={styles.frame} src="/api/v1/books/frames/pdf" sandbox="allow-scripts" title={tr.text(book.title)} data-state={state} />
      {state === 'loading' && (lock === 'asked' || lock === 'wrong') ? (
        <form className={`${styles.waiting} ${styles.lock}`} onSubmit={unlock}>
          <h2>{tr.password.title}</h2>
          <label className={styles.query}>
            <span>{tr.password.label}</span>
            <input key={lock} name="pdf" type="password" autoComplete="off" autoFocus aria-invalid={lock === 'wrong'} aria-describedby="pdf-lock" />
          </label>
          <p id="pdf-lock" role={lock === 'wrong' ? 'alert' : undefined}>
            {lock === 'wrong' ? tr.password.wrong : tr.password.hint}
          </p>
          <Button variant="contrast" type="submit">
            {tr.password.open}
          </Button>
        </form>
      ) : (
        state === 'loading' && <Opening id={book.id} />
      )}
      {state === 'failed' && (
        <div className={styles.waiting} role="alert">
          <p>{tr.pdfFailed}</p>
          <Button
            variant="contrast"
            onClick={() => {
              setState('loading')
              setAttempt((n) => n + 1)
            }}
          >
            {t.books.retry}
          </Button>
        </div>
      )}
    </div>
  )
}
