import { ArrowLeft, Bookmark as BookmarkIcon, BookOpen, ChevronLeft, ChevronRight, Headphones, List, Lock, Maximize, Minimize, Search, Sun, Type } from 'lucide-react'
import { lazy, Suspense, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Toaster } from '../../design/primitives/Toaster'
import { buttonClass } from '../../design/primitives/buttonClass'
import { dismissToast, toast } from '../../design/primitives/toast'
import { bookPath, readerPath } from '../../lib/books'
import { usePageTitle } from '../../lib/title'
import { t } from '../../i18n'
import { AloudBar } from './AloudBar'
import { useAloud } from './aloud'
import { booksApi, listBooks, percentText, readable } from './data'
import type { ApiBook, Book, BookFile, Bookmark, BookNote, BookProgress, Content, Hit, NoteColor } from './data'
import { EpubView } from './EpubView'
import { RollBar } from './RollBar'
import { dims, entryAt, flatten, isDark, keepLook, loadLook, paperNow, papers, percentAt, placeAt, sizes, spans } from './look'
import type { Look, Paper } from './look'
import { Opening } from './Opening'
import { minutesLeft, usePace } from './pace'
import { ContentsPanel, NotesPanel, Panel, SearchPanel, SettingsPanel } from './Panels'
import { Footnote, NoteCard, Picture, SelectionBar } from './Passage'
import type { Box, Passage, Shown, Target, ViewHandle } from './view'
import { useAwake } from './useAwake'
import { useProgress } from './useProgress'
import { useTime } from './useTime'
import styles from './Reader.module.css'

const PdfView = lazy(() => import('./PdfView').then((m) => ({ default: m.PdfView })))

const night = '(prefers-color-scheme: dark)' // i18n-ignore: media query
/** Whether the device is in its dark colours, as it changes. */
const useNight = () =>
  useSyncExternalStore(
    (l) => {
      const m = window.matchMedia(night)
      m.addEventListener('change', l)
      return () => m.removeEventListener('change', l)
    },
    () => window.matchMedia(night).matches,
  )

const paperOf = (theme: Paper) => {
  const p = papers[theme]
  return { '--paper': p.paper, '--ink': p.ink, '--soft': p.soft, '--mark': p.accent, '--raise': p.raise, '--dim': p.dim, colorScheme: isDark(theme) ? 'dark' : 'light' } as CSSProperties
}

/** The ProtoFlix reader for books: the whole screen, nothing of the site around it. */
export function ReaderPage({ language }: { language?: string }) {
  const { id = '' } = useParams()
  const [params] = useSearchParams()
  const wanted = params.get('fichier')
  const fresh = params.get('debut') === '1'
  const [open, setOpen] = useState<{ key: string; book?: Book; file?: BookFile; content?: Content; failed?: boolean } | null>(null)
  const key = `${id} ${wanted} ${fresh}`

  useEffect(() => {
    const stop = new AbortController()
    void (async () => {
      let book: Book | undefined
      try {
        book = await booksApi.get(id, stop.signal)
        const files = readable(book)
        const file = files.find((f) => f.id === wanted) ?? files.find((f) => f.id === book?.progress?.file_id) ?? files[0]
        const content = file && (await booksApi.content(id, file.id, stop.signal))
        if (!stop.signal.aborted) setOpen({ key, book, file, content })
      } catch {
        if (!stop.signal.aborted) setOpen({ key, book, failed: true })
      }
    })()
    return () => stop.abort()
  }, [id, wanted, key])

  const now = open?.key === key ? open : null
  usePageTitle(now?.book?.title)
  if (now?.book && now.file && now.content) return <Reader key={key} book={now.book} file={now.file} content={now.content} fresh={fresh} language={language ?? now.book.language} />
  const locked = now && !now.failed
  if (!now)
    return (
      <main className={styles.reader} style={paperOf(paperNow(loadLook().theme, window.matchMedia(night).matches))}>
        <Opening id={id} />
      </main>
    )
  return (
    <main className={styles.reader} style={paperOf(paperNow(loadLook().theme, window.matchMedia(night).matches))}>
      <div className={styles.waiting} role="alert">
        {locked ? <Lock size={26} aria-hidden="true" /> : <BookOpen size={26} aria-hidden="true" />}
        <p>{locked ? t.books.page.protectedTitle : now.book ? t.books.loadFailed : t.books.page.notFound}</p>
        <Link to={now.book ? bookPath(id) : '/livres'} className={buttonClass('contrast')}>
          {t.books.reader.endBack}
        </Link>
      </div>
    </main>
  )
}

type Open = 'contents' | 'search' | 'settings' | null
type Beside = { kind: 'words'; words: Passage; box: Box } | { kind: 'note'; id: string; box: Box; write: boolean } | { kind: 'foot'; text: string; to: Target; box: Box }

const TIP = 'protoflix.books.tip' // i18n-ignore: storage key

function startOf(book: Book, file: BookFile, content: Content, fresh: boolean): Target {
  const p = book.progress
  return fresh || !p || p.finished ? { place: 0, offset: 0 } : placeIn(p, file, content)
}

const placeIn = (p: BookProgress, file: BookFile, content: Content): Target => {
  if (p.file_id === file.id) return { place: p.place, offset: p.offset }
  // Another edition of the book: about as far.
  return content.format === 'epub' ? placeAt(content.lengths, p.percent) : { place: Math.round(p.percent * Math.max(0, content.pages - 1)), offset: 0 }
}

function Reader({ book, file, content, fresh, language }: { book: Book; file: BookFile; content: Content; fresh: boolean; language: string }) {
  const tr = t.books.reader
  const navigate = useNavigate()
  const view = useRef<ViewHandle>(null)
  const [look, setLook] = useState(loadLook)
  const [bars, setBars] = useState(true)
  const [panel, setPanel] = useState<Open>(null)
  const [shown, setShown] = useState<Shown | null>(null)
  const [start] = useState(() => startOf(book, file, content, fresh))
  const [marks, setMarks] = useState<Bookmark[]>([])
  const [notes, setNotes] = useState<BookNote[]>([])
  const [tab, setTab] = useState<'toc' | 'notes'>('toc')
  const [beside, setBeside] = useState<Beside | null>(null)
  const [picture, setPicture] = useState<{ blob: Blob; alt: string } | null>(null)
  const [full, setFull] = useState(false)
  const [link, setLink] = useState<string | null>(null)
  const [ended, setEnded] = useState(false)
  // A PDF says its outline and its pages once open.
  const [found, setFound] = useState<{ toc: Content['toc']; pages: number } | null>(null)
  const pdf = content.format === 'pdf'
  const pages = found?.pages || content.pages
  const lines = useMemo(() => flatten(found?.toc ?? content.toc), [found, content.toc])
  const here = shown ? entryAt(lines, shown.place, shown.offset) : -1
  const heading = here >= 0 ? lines[here].title : ''
  const dark = useNight()
  // A PDF in white on black goes with the darkest paper around it.
  const theme = pdf && look.invert ? 'night' : paperNow(look.theme, dark)
  const seen = useMemo(() => ({ ...look, theme }), [look, theme])
  const { pace, seen: pageSeen } = usePace()
  const aloud = useAloud(view, shown, language, content.lengths.length)
  // The text runs by itself, at the pace of its reader.
  const [roll, setRoll] = useState<'off' | 'on' | 'paused'>('off')
  const scroll = look.flow === 'scroll' && !content.fixed && !pdf
  const rolling = scroll && roll !== 'off'
  const [glow, setGlow] = useState(0)
  const timeSign = useTime(book.id)
  useAwake(shown, aloud.state === 'playing' || (rolling && roll === 'on'))
  const { keep, finish } = useProgress(book, file, (p) => view.current?.go(placeIn(p, file, content)))

  const change = (patch: Partial<Look>) =>
    setLook((l) => {
      const next = { ...l, ...patch }
      keepLook(next)
      return next
    })

  useEffect(() => {
    const stop = new AbortController()
    booksApi.bookmarks(book.id, stop.signal).then(setMarks, () => {})
    booksApi.notes(book.id, stop.signal).then(setNotes, () => {})
    return () => stop.abort()
  }, [book.id])
  useEffect(() => {
    const seen = () => setFull(!!document.fullscreenElement)
    document.addEventListener('fullscreenchange', seen)
    return () => document.removeEventListener('fullscreenchange', seen)
  }, [])

  // The gestures, said once on this device.
  useEffect(() => {
    if (!shown || pdf) return
    try {
      if (localStorage.getItem(TIP)) return
      localStorage.setItem(TIP, '1')
    } catch {
      return
    }
    toast(tr.tip, { ms: 9000 })
  }, [shown, pdf, tr.tip])

  // Those of this very file: another edition has other places.
  const own = useMemo(() => notes.filter((n) => n.file_id === file.id || n.file_id === null).sort((a, b) => a.place - b.place || a.offset - b.offset), [notes, file.id])
  const noteName = (n: BookNote) => lines[entryAt(lines, n.place, n.offset)]?.title ?? tr.chapter(n.place + 1)
  const failed = () => toast(tr.noteFailed)
  const highlight = (words: Passage, box: Box, color: NoteColor, write = false) => {
    if (!shown) return
    const place = shown.place
    view.current?.unselect()
    setBeside(null)
    booksApi.addNote(book.id, { file_id: file.id, place, offset: words.offset, length: words.length, percent: percentAt(content.lengths, place, words.offset), color, quote: words.text }).then((n) => {
      // What it covers gives way to it, unless something was written there.
      const under = own.filter((o) => o.place === place && !o.note && o.offset >= n.offset && o.offset + o.length <= n.offset + n.length)
      setNotes((l) => [...l.filter((o) => !under.includes(o)), n])
      for (const o of under) booksApi.removeNote(book.id, o.id).catch(() => {})
      if (write) setBeside({ kind: 'note', id: n.id, box, write: true })
    }, failed)
  }
  const editNote = (n: BookNote, patch: { color?: NoteColor; note?: string }) => {
    setNotes((l) => l.map((o) => (o.id === n.id ? { ...o, ...patch } : o)))
    booksApi.editNote(book.id, n.id, patch).catch(() => {
      setNotes((l) => l.map((o) => (o.id === n.id ? n : o)))
      failed()
    })
  }
  const removeNote = (n: BookNote) => {
    setBeside(null)
    setNotes((l) => l.filter((o) => o.id !== n.id))
    booksApi.removeNote(book.id, n.id).then(
      () =>
        toast(tr.noteRemoved, {
          action: {
            label: tr.undo,
            run: () => void booksApi.addNote(book.id, { file_id: n.file_id, place: n.place, offset: n.offset, length: n.length, percent: n.percent, color: n.color, quote: n.quote, note: n.note }).then((back) => setNotes((l) => [...l, back]), failed),
          },
        }),
      () => {
        setNotes((l) => [...l, n])
        failed()
      },
    )
  }
  const copy = (text: string) =>
    void (navigator.clipboard?.writeText(text) ?? Promise.reject(new Error())).then(
      () => toast(tr.copied),
      () => toast(tr.copyFailed),
    )
  const words = beside?.kind === 'words' ? beside : null
  const noted = beside?.kind === 'note' ? own.find((n) => n.id === beside.id) : undefined

  // Marks of this very file, on what the screen shows.
  const mine = marks.filter((m) => m.file_id === file.id || m.file_id === null)
  const marked = shown ? mine.filter((m) => m.place === shown.place && (pdf || (m.offset >= shown.offset && m.offset < shown.until))) : []

  const leave = () => {
    if (document.fullscreenElement) void document.exitFullscreen()
    const idx = (window.history.state as { idx?: number } | null)?.idx ?? 0
    if (idx > 0) void navigate(-1)
    else void navigate(bookPath(book.id), { replace: true })
  }
  const contents = (which: 'toc' | 'notes') => {
    setPanel((p) => (p === 'contents' && tab === which ? null : 'contents'))
    setTab(which)
  }
  const listen = () => {
    setRoll('off')
    if (aloud.state === 'off') void aloud.start()
    else aloud.stop()
  }
  const run = () => {
    if (pdf || content.fixed) return
    if (rolling) return setRoll('off')
    aloud.stop()
    if (look.flow !== 'scroll') change({ flow: 'scroll' })
    setPanel(null)
    setRoll('on')
  }
  const brighten = (by: number) => {
    setLook((l) => {
      const next = { ...l, bright: Math.min(1, Math.max(dims.min, l.bright + by)) }
      keepLook(next)
      return next
    })
    setGlow((n) => n + 1)
  }
  useEffect(() => {
    if (!glow) return
    const timer = setTimeout(() => setGlow(0), 900)
    return () => clearTimeout(timer)
  }, [glow])
  const toggle = (p: Open) => setPanel((now) => (now === p ? null : p))
  const toggleFull = () => void (document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen?.())?.catch(() => {})
  const labelOf = (s: Shown) => [heading || (pdf ? tr.page(s.place + 1) : tr.chapter(s.place + 1)), s.text].filter(Boolean).join(' : ').slice(0, 280)
  const mark = () => {
    if (!shown) return
    if (marked.length) {
      const gone = marked.map((m) => m.id)
      setMarks((l) => l.filter((m) => !gone.includes(m.id)))
      Promise.all(gone.map((m) => booksApi.removeBookmark(book.id, m))).then(
        () => toast(tr.unbookmarked),
        () => {
          setMarks((l) => [...l, ...marked])
          toast(tr.bookmarkFailed)
        },
      )
      return
    }
    booksApi.addBookmark(book.id, { file_id: file.id, place: shown.place, offset: shown.offset, percent: shown.percent, label: labelOf(shown) }).then(
      (m) => {
        setMarks((l) => [...l, m])
        toast(tr.bookmarked)
      },
      () => toast(tr.bookmarkFailed),
    )
  }
  const size = (by: number) => {
    if (pdf) view.current?.zoom?.(by > 0 ? 1 : -1)
    else change({ size: Math.min(sizes.max, Math.max(sizes.min, look.size + by * sizes.step)) })
  }
  const step = (by: 1 | -1, line = false) => {
    view.current?.step(by, line)
    if (!panel) setBars(false)
  }
  const rtl = content.rtl
  const onKey = (key: string, ctrl: boolean) => {
    switch (key) {
      case 'ArrowRight':
        return step(rtl ? -1 : 1)
      case 'ArrowLeft':
        return step(rtl ? 1 : -1)
      case 'ArrowDown':
      case 'PageDown':
      case ' ':
        return rolling && key === ' ' ? setRoll(roll === 'on' ? 'paused' : 'on') : step(1, true)
      case 'ArrowUp':
      case 'PageUp':
        return step(-1, true)
      case 'Home':
        return view.current?.go({ place: 0, offset: 0 })
      case 'End':
        return view.current?.go(pdf ? { place: Math.max(0, pages - 1) } : { place: content.lengths.length - 1, end: true })
      case 'Escape':
        if (picture) setPicture(null)
        else if (beside) {
          view.current?.unselect()
          setBeside(null)
          view.current?.focus()
        } else if (panel) setPanel(null)
        else if (document.fullscreenElement) void document.exitFullscreen()
        else leave()
        return
      case '+':
      case '=':
        return size(1)
      case '-':
        return size(-1)
      case '/':
        return setPanel('search')
      default: {
        const k = key.toLowerCase()
        if (k === 'f') return ctrl ? setPanel('search') : toggleFull()
        if (ctrl) return
        if (k === 't') contents('toc')
        else if (k === 'n') contents('notes')
        else if (k === 'l' && !pdf && aloud.can) listen()
        else if (k === 'a') run()
        else if (k === 'h' && words) highlight(words.words, words.box, 'yellow')
        else if (k === 'm') mark()
      }
    }
  }
  const keys = useRef(onKey)
  useEffect(() => {
    keys.current = onKey
  })
  // The same keys when the focus is on the bars or nowhere; the frame sends its own.
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.altKey || e.metaKey || document.getElementById('root')?.inert) return
      const el = e.target as HTMLElement
      if (e.ctrlKey && e.key.toLowerCase() !== 'f') return
      const typing = !!el.closest?.('input, textarea, select, [role="radiogroup"], [contenteditable]') // i18n-ignore: selector
      if (typing && e.key !== 'Escape' && !e.ctrlKey) return
      if ((e.key === ' ' || e.key === 'Enter') && el.closest?.('button, a')) return // i18n-ignore: selector
      if (el.closest?.('[data-panel]') && !['Escape', 'f'].includes(e.key)) return
      if (!/^(Arrow(Left|Right|Up|Down)|Page(Up|Down)|Home|End|Escape| |[+=/-]|[aAfFtTmMnNlLhH])$/.test(e.key)) return
      e.preventDefault()
      keys.current(e.key, e.ctrlKey)
    }
    window.addEventListener('keydown', down)
    return () => window.removeEventListener('keydown', down)
  }, [])

  const follow = (to: Target) => {
    left()
    view.current?.go(to)
    if (window.innerWidth < 900) setPanel(null)
  }
  /** Gone elsewhere at one stroke: the way back is offered. */
  const left = (said = tr.moved) => {
    if (!shown) return
    const from = { place: shown.place, offset: shown.offset }
    toast(said, { ms: 9000, action: { label: tr.returnTo, run: () => view.current?.go(from) } })
  }
  const external = (url: string) => {
    try {
      const u = new URL(url)
      if (u.protocol === 'https:' || u.protocol === 'http:') setLink(u.href)
    } catch {
      // not an address
    }
  }

  const props = {
    ref: view, book, file, content, look: seen, start, notes: own,
    onShown: (s: Shown) => {
      if (s.place !== shown?.place || s.offset !== shown.offset) setBeside(null)
      setShown(s)
      pageSeen(s)
      timeSign()
      keep(s)
      if (s.end && roll === 'on') setRoll('off')
    },
    onEnd: () => {
      finish()
      setEnded(true)
    },
    onSelect: (p: (Passage & { box: Box }) | null) => {
      if (p) dismissToast()
      setBeside((b) => (p ? { kind: 'words', words: { offset: p.offset, length: p.length, text: p.text }, box: p.box } : b?.kind === 'words' ? null : b))
    },
    onMark: (nid: string, box: Box) => setBeside({ kind: 'note', id: nid, box, write: false }),
    onFootnote: (text: string, to: Target, box: Box) => {
      dismissToast()
      setBeside({ kind: 'foot', text, to, box })
    },
    onBright: brighten,
    auto: rolling && roll === 'on' ? (pace / 60) * look.roll : 0,
    onPicture: (blob: Blob, alt: string) => setPicture({ blob, alt }),
    onTap: () => (beside ? setBeside(null) : panel ? setPanel(null) : rolling ? setRoll(roll === 'on' ? 'paused' : 'on') : setBars((b) => !b)),
    onKey, onLink: () => left(tr.jumped), onExternal: external,
    onZoom: (zoom: number | 'page') => change(zoom === 'page' ? { fit: zoom } : { fit: 'real', zoom }),
  }
  const percent = shown?.percent ?? 0
  const still = shown && !pdf && !content.fixed && content.lengths.some((n) => n > 400) ? minutesLeft(content.lengths, shown, pace) : null
  const times = useMemo(() => (pdf || content.fixed ? [] : spans(lines, content.lengths).map((n) => (n / pace >= 1 ? tr.minutes(n / pace) : ''))), [pdf, content, lines, pace, tr])
  const ticks = useMemo(() => {
    if (pdf) return []
    const at = lines.filter((l) => l.depth === 0 && l.chapter >= 0).map((l) => percentAt(content.lengths, l.chapter, l.offset))
    return at.length > 60 ? [] : at.filter((x) => x > 0.004 && x < 0.996)
  }, [pdf, lines, content.lengths])
  const jump = (v: number) => {
    left()
    view.current?.go(pdf ? { place: v } : placeAt(content.lengths, v / 1000))
  }
  const tint = look.bright < 1 || look.warm > 0 ? `rgb(${[1, 1 - 0.2 * look.warm, 1 - 0.55 * look.warm].map((c) => Math.round(255 * look.bright * c)).join(' ')})` : ''

  return (
    <main className={styles.reader} style={paperOf(theme)} data-aloud={aloud.state === 'off' && !rolling ? undefined : ''} data-bars={bars || panel ? '' : undefined} data-panel-open={panel ?? undefined} aria-label={tr.region}>
      <header className={styles.top}>
        <Tool label={tr.back} onClick={leave}>
          <ArrowLeft size={20} />
        </Tool>
        <p className={styles.name}>
          <b>{book.title}</b>
          {heading && <span>{heading}</span>}
        </p>
        <Tool label={tr.contents} pressed={panel === 'contents'} onClick={() => contents(panel === 'contents' ? tab : 'toc')}>
          <List size={20} />
        </Tool>
        <Tool label={tr.search} pressed={panel === 'search'} onClick={() => toggle('search')}>
          <Search size={19} />
        </Tool>
        {!pdf && aloud.can && (
          <Tool label={aloud.state === 'off' ? tr.aloud.start : tr.aloud.stop} on={aloud.state !== 'off'} onClick={listen}>
            <Headphones size={20} />
          </Tool>
        )}
        <Tool label={tr.settings} pressed={panel === 'settings'} onClick={() => toggle('settings')}>
          <Type size={19} />
        </Tool>
        <Tool label={full ? tr.exitFullscreen : tr.fullscreen} onClick={toggleFull} className={styles.wide}>
          {full ? <Minimize size={19} /> : <Maximize size={19} />}
        </Tool>
        <Tool label={marked.length ? tr.unbookmark : tr.bookmark} onClick={mark} className={styles.ribbonTool} on={marked.length > 0}>
          <BookmarkIcon size={20} fill={marked.length ? 'currentColor' : 'none'} />
        </Tool>
      </header>

      <div className={styles.stage}>
        <button type="button" className={styles.edge} tabIndex={-1} aria-hidden="true" data-side={rtl ? 'next' : 'previous'} onClick={() => step(rtl ? 1 : -1)}>
          <ChevronLeft size={26} strokeWidth={1.6} />
        </button>
        {pdf ? (
          <Suspense fallback={<p className={styles.waiting}>{tr.opening}</p>}>
            <PdfView {...props} onOpened={setFound} />
          </Suspense>
        ) : (
          <EpubView {...props} />
        )}
        <button type="button" className={styles.edge} tabIndex={-1} aria-hidden="true" data-side={rtl ? 'previous' : 'next'} onClick={() => step(rtl ? -1 : 1)}>
          <ChevronRight size={26} strokeWidth={1.6} />
        </button>
        {marked.length > 0 && <span className={styles.ribbon} aria-hidden="true" />}
      </div>

      <footer className={styles.foot}>
        <div className={styles.travel}>
          <Tool label={tr.previous} onClick={() => step(-1)}>
            <ChevronLeft size={20} />
          </Tool>
          <Track max={pdf ? Math.max(1, pages - 1) : 1000} value={pdf ? (shown?.place ?? 0) : Math.round(percent * 1000)} text={(v) => (pdf ? tr.pageOf(v + 1, pages) : [percentText(v / 1000), nameAt(lines, content, v / 1000)].filter(Boolean).join(', '))} rtl={rtl} ticks={ticks} onGo={jump} peek={pdf ? undefined : (v) => view.current?.peek(placeAt(content.lengths, v / 1000)) ?? Promise.resolve('')} name={(v) => (pdf ? '' : nameAt(lines, content, v / 1000))} />
          <Tool label={tr.next} onClick={() => step(1)}>
            <ChevronRight size={20} />
          </Tool>
        </div>
        <p className={`${styles.caption} tabular`}>
          {shown && <span>{pdf ? tr.pageOf(shown.place + 1, pages) : percentText(percent)}</span>}
          {shown && still && (
            <>
              <span>
                {!scroll && <span className={styles.pages}>{[tr.left(shown.pages - shown.page - 1), still.chapter >= 1 && tr.minutes(still.chapter)].filter(Boolean).join(' · ')}</span>}
                {still.chapter >= 1 && <span className={styles.brief}>{tr.chapterTime(tr.minutes(still.chapter))}</span>}
              </span>
              <span>{still.book >= 1 && tr.bookTime(tr.minutes(still.book))}</span>
            </>
          )}
        </p>
      </footer>
      {/* Said once per chapter: a voice reads the text itself, page turns would only cut it. */}
      <p className="visually-hidden" aria-live="polite">
        {heading}
      </p>

      {panel && (
        <Panel title={panel === 'contents' ? tr.contents : panel === 'search' ? tr.search : tr.settings} onClose={() => setPanel(null)}>
          {panel === 'contents' && !pdf && (
            <div role="tablist" className={styles.tabs}>
              {(['toc', 'notes'] as const).map((id) => (
                <button key={id} type="button" role="tab" aria-selected={tab === id} onClick={() => setTab(id)}>
                  {id === 'toc' ? tr.chapters : tr.notesTab(own.length)}
                </button>
              ))}
            </div>
          )}
          {panel === 'contents' && tab === 'notes' && !pdf && (
            <NotesPanel
              notes={own}
              title={book.title}
              nameOf={noteName}
              onGo={(n) => follow({ place: n.place, offset: n.offset })}
              onEdit={(n, el) => {
                const b = el.getBoundingClientRect()
                setBeside({ kind: 'note', id: n.id, box: { left: b.left, top: b.top, width: b.width, height: b.height }, write: true })
              }}
              onRemove={removeNote}
            />
          )}
          {panel === 'contents' && (tab === 'toc' || pdf) && (
            <ContentsPanel
              times={times}
              lines={lines}
              here={here}
              pdf={pdf}
              marks={mine}
              onGo={follow}
              onRemove={(m) => {
                setMarks((l) => l.filter((x) => x.id !== m.id))
                booksApi.removeBookmark(book.id, m.id).catch(() => {
                  setMarks((l) => [...l, m])
                  toast(tr.bookmarkFailed)
                })
              }}
            />
          )}
          {panel === 'search' && <SearchPanel nameOf={(h: Hit) => (pdf ? tr.page(h.chapter + 1) : (lines[entryAt(lines, h.chapter, h.offset)]?.title ?? tr.chapter(h.chapter + 1)))} search={(q, s) => view.current!.search(q, s)} onShow={(hits, h) => {
            view.current?.highlight(hits, h)
            if (h && window.innerWidth < 900) setPanel(null)
          }} />}
          {panel === 'settings' && <SettingsPanel look={look} pdf={pdf} fixed={content.fixed} onChange={change} onSize={size} onRoll={run} />}
        </Panel>
      )}

      {words && (
        <SelectionBar
          box={words.box}
          onPick={(c) => highlight(words.words, words.box, c)}
          onNote={() => highlight(words.words, words.box, 'yellow', true)}
          onCopy={() => {
            copy(words.words.text)
            view.current?.unselect()
          }}
          onListen={
            aloud.can
              ? () => {
                  view.current?.unselect()
                  void aloud.start(words.words.offset)
                }
              : undefined
          }
        />
      )}
      {beside?.kind === 'note' && noted && (
        <NoteCard key={noted.id} note={noted} box={beside.box} write={beside.write} onChange={(p) => editNote(noted, p)} onRemove={() => removeNote(noted)} onCopy={() => copy([noted.quote, noted.note].filter(Boolean).join('\n\n'))} onClose={() => setBeside(null)} />
      )}
      {beside?.kind === 'foot' && (
        <Footnote
          text={beside.text}
          box={beside.box}
          onFollow={() => {
            follow(beside.to)
            setBeside(null)
          }}
          onClose={() => {
            setBeside(null)
            view.current?.focus()
          }}
        />
      )}
      {aloud.state !== 'off' && <AloudBar aloud={aloud} />}
      {rolling && aloud.state === 'off' && <RollBar running={roll === 'on'} rate={look.roll} onToggle={() => setRoll(roll === 'on' ? 'paused' : 'on')} onRate={(r) => change({ roll: r })} onStop={() => setRoll('off')} />}
      {glow > 0 && (
        <div className={styles.glow} aria-hidden="true">
          <Sun size={18} />
          <i style={{ '--at': (look.bright - dims.min) / (1 - dims.min) } as CSSProperties} />
          <span className="tabular">{percentText(look.bright)}</span>
        </div>
      )}
      {picture && <Picture picture={picture.blob} alt={picture.alt} onClose={() => setPicture(null)} />}
      {tint && <div className={styles.tint} style={{ background: tint }} aria-hidden="true" />}

      {link && (
        <Dialog labelledBy="book-link" onClose={() => setLink(null)}>
          <div className={styles.ask}>
            <h2 id="book-link">{tr.linkTitle}</h2>
            <p>{tr.linkText}</p>
            <p className={styles.address}>{link}</p>
            <footer>
              <Button variant="secondary" onClick={() => setLink(null)}>
                {t.common.cancel}
              </Button>
              <a className={buttonClass('contrast')} href={link} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer" onClick={() => setLink(null)}>
                {tr.openLink}
              </a>
            </footer>
          </div>
        </Dialog>
      )}
      {ended && <TheEnd book={book} onStay={() => setEnded(false)} />}
      <Toaster />
    </main>
  )
}

const nameAt = (lines: ReturnType<typeof flatten>, content: Content, percent: number) => {
  const p = placeAt(content.lengths, percent)
  return lines[entryAt(lines, p.place, p.offset)]?.title ?? ''
}

function Tool({ label, onClick, children, pressed, on, className }: { label: string; onClick: () => void; children: ReactNode; pressed?: boolean; on?: boolean; className?: string }) {
  return (
    <button type="button" className={`${styles.tool} ${className ?? ''}`} aria-label={label} title={label} aria-expanded={pressed} data-on={pressed || on || undefined} onClick={onClick}>
      {children}
    </button>
  )
}

type TrackProps = { ticks: number[]; value: number; max: number; text: (v: number) => string; name: (v: number) => string; rtl: boolean; onGo: (v: number) => void; peek?: (v: number) => Promise<string> }

/** The whole book in one line: a hand running along it sees what is there, and goes once lifted. */
function Track({ value, max, text, name, rtl, ticks, onGo, peek }: TrackProps) {
  const [held, setHeld] = useState<number | null>(null)
  const [words, setWords] = useState<{ v: number; text: string } | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const down = useRef(false)
  const last = useRef<number | null>(null)
  const now = useRef({ onGo, peek })
  useEffect(() => {
    now.current = { onGo, peek }
  })
  useEffect(() => () => clearTimeout(timer.current), [])
  useEffect(() => {
    if (held === null) return
    const stop = new AbortController()
    const wait = setTimeout(() => {
      now.current.peek?.(held).then(
        (s) => !stop.signal.aborted && setWords({ v: held, text: s }),
        () => {},
      )
    }, 90)
    return () => {
      stop.abort()
      clearTimeout(wait)
    }
  }, [held])
  const go = () => {
    clearTimeout(timer.current)
    const to = last.current
    last.current = null
    setHeld(null)
    setWords(null)
    if (to !== null) now.current.onGo(to)
  }
  const lift = () => {
    down.current = false
    // The last move of the hand may come after it is lifted.
    timer.current = setTimeout(go, 0)
  }
  const v = Math.min(max, held ?? value)
  return (
    <span className={styles.track} dir={rtl ? 'rtl' : 'ltr'} style={{ '--at': v / max } as CSSProperties}>
      {ticks.map((x) => (
        <i key={x} aria-hidden="true" style={{ '--t': x } as CSSProperties} />
      ))}
      <input
        type="range"
        min={0}
        max={max}
        value={v}
        aria-label={t.books.reader.position}
        aria-valuetext={text(v)}
        onPointerDown={() => {
          down.current = true
          dismissToast() // it would hide what is shown there
        }}
        onPointerUp={lift}
        onPointerCancel={lift}
        onChange={(e) => {
          const to = (last.current = Number(e.target.value))
          setHeld(to)
          clearTimeout(timer.current)
          // By the keys, once they rest.
          if (!down.current) timer.current = setTimeout(go, 600)
        }}
      />
      {held !== null &&
        (peek ? (
          <span className={styles.peek} aria-hidden="true">
            <span>
              <b>{name(held)}</b>
              <small className="tabular">{percentText(held / max)}</small>
            </span>
            <q data-old={words?.v === held ? undefined : ''}>{words?.text}</q>
          </span>
        ) : (
          <output className={styles.bubble} aria-hidden="true">
            {text(held)}
          </output>
        ))}
    </span>
  )
}

/** The last page turned: what to read next, when the series goes on. */
function TheEnd({ book, onStay }: { book: Book; onStay: () => void }) {
  const tr = t.books.reader
  const [next, setNext] = useState<ApiBook | null>(null)
  const s = book.series
  useEffect(() => {
    if (!s || s.index == null || book.own) return
    const stop = new AbortController()
    const after = s.index
    listBooks({ series: s.key, sort: 'series', limit: 200 }, '', stop.signal)
      .then((p) => setNext(p.items.find((b) => (b.series?.index ?? -1) > after && b.formats.length > 0) ?? null))
      .catch(() => {})
    return () => stop.abort()
  }, [s, book.own])
  const [took, setTook] = useState(0)
  useEffect(() => {
    const stop = new AbortController()
    booksApi.time(book.id, stop.signal).then(
      (r) => setTook(r.days.reduce((n, d) => n + d.seconds, 0) / 60),
      () => {},
    )
    return () => stop.abort()
  }, [book.id])
  return (
    <Dialog labelledBy="book-end" onClose={onStay}>
      <div className={styles.ask}>
        <h2 id="book-end">{tr.endTitle}</h2>
        <p>{tr.endText(book.title)}</p>
        {took >= 10 && <p>{tr.endTime(tr.minutes(took))}</p>}
        <footer>
          <Button variant="ghost" onClick={onStay}>
            {tr.endStay}
          </Button>
          <Link to={bookPath(book.id)} replace className={buttonClass(next ? 'secondary' : 'contrast')}>
            {tr.endBack}
          </Link>
          {next && (
            <Link to={readerPath(next.id)} replace className={buttonClass('contrast')}>
              {tr.endNext(next.title)}
            </Link>
          )}
        </footer>
      </div>
    </Dialog>
  )
}
