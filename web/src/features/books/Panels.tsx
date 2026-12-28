import { ChevronsDown, Copy, Minus, PenLine, Plus, RotateCcw, Trash2, X } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { CSSProperties, KeyboardEvent, ReactNode } from 'react'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { percentText } from './data'
import type { Bookmark, BookNote, Hit, Hits, NoteColor } from './data'
import { colors, dims, families, inkOf, papers, sizes, usual, zooms } from './look'
import type { Look, Paper, TocLine } from './look'
import type { Target } from './view'
import styles from './Reader.module.css'

/**
 * A sheet beside the text, never over all of it: what is chosen here shows at once on
 * the page. Not a modal: the book stays live behind.
 */
export function Panel({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const id = useId()
  const box = useRef<HTMLElement>(null)
  useEffect(() => {
    const back = document.activeElement as HTMLElement | null
    const el = box.current
    ;(el?.querySelector<HTMLElement>('[data-autofocus]') ?? el?.querySelector<HTMLElement>('h2'))?.focus()
    return () => {
      if (el?.contains(document.activeElement) || document.activeElement === document.body) back?.focus?.()
    }
  }, [title])
  return (
    <aside ref={box} className={styles.panel} aria-labelledby={id} data-panel="">
      <header className={styles.panelHead}>
        <h2 id={id} tabIndex={-1}>
          {title}
        </h2>
        <button type="button" className={styles.tool} aria-label={t.common.close} title={t.common.close} onClick={onClose}>
          <X size={19} />
        </button>
      </header>
      <div className={styles.panelBody}>{children}</div>
    </aside>
  )
}

/** One choice among a few, on paper: a radio group with a single tab stop. */
function Choice<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: { id: T; label: string; style?: CSSProperties }[]; onChange: (v: T) => void }) {
  const id = useId()
  const keys = (e: KeyboardEvent<HTMLDivElement>) => {
    const by = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0
    if (!by) return
    e.preventDefault()
    const i = (options.findIndex((o) => o.id === value) + by + options.length) % options.length
    onChange(options[i].id)
    e.currentTarget.querySelectorAll<HTMLElement>('[role="radio"]')[i]?.focus()
  }
  return (
    <div className={styles.setting}>
      <span id={id} className={styles.settingName}>
        {label}
      </span>
      <div role="radiogroup" aria-labelledby={id} className={styles.choice} onKeyDown={keys}>
        {options.map((o) => (
          <button key={o.id} type="button" role="radio" aria-checked={o.id === value} tabIndex={o.id === value ? 0 : -1} style={o.style} onClick={() => onChange(o.id)}>
            {o.label}
          </button>
        ))}
      </div>
    </div>
  )
}

const listOf = <T extends string>(names: Record<T, string>) => (Object.keys(names) as T[]).map((id) => ({ id, label: names[id] }))

/** One value on a line, from low to high. */
function Slide({ label, value, min, max, step, text, onChange }: { label: string; value: number; min: number; max: number; step: number; text: string; onChange: (v: number) => void }) {
  return (
    <div className={styles.slide}>
      <span className={styles.settingName}>{label}</span>
      <span className={`${styles.slideValue} tabular`}>{text}</span>
      <input type="range" min={min} max={max} step={step} value={value} aria-label={label} aria-valuetext={text} style={{ '--at': (value - min) / (max - min) } as CSSProperties} onChange={(e) => onChange(Number(e.target.value))} />
    </div>
  )
}

function Check({ label, hint, value, onChange }: { label: string; hint: string; value: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className={styles.check}>
      <span>
        <b>{label}</b>
        <small>{hint}</small>
      </span>
      <input type="checkbox" role="switch" checked={value} onChange={(e) => onChange(e.target.checked)} />
    </label>
  )
}

const whole = (p: number) => percentText(1).replace('100', String(Math.round(p * 100)))

export function SettingsPanel({ look, pdf, fixed, onChange, onSize, onRoll }: { onRoll: () => void; look: Look; pdf: boolean; fixed: boolean; onChange: (p: Partial<Look>) => void; onSize: (by: number) => void }) {
  const tr = t.books.reader
  const names = Object.keys(papers) as Paper[]
  const themes = (['auto', ...names] as Look['theme'][]).map((id) => {
    const p = papers[id === 'auto' ? 'light' : id]
    return { id, label: tr.themes[id], style: { '--p': id === 'auto' ? `linear-gradient(${papers.light.paper} 74%, ${papers.dark.paper} 74%)` : p.paper, '--i': p.ink } as CSSProperties } // i18n-ignore: gradient
  })
  const fonts = listOf(tr.fonts).map((f) => ({ ...f, style: { fontFamily: families[f.id] || undefined } }))
  const stepper = (name: string, less: string, more: string, text: string, low: boolean, high: boolean, letters = false) => (
    <div className={styles.setting}>
      <span className={styles.settingName}>{name}</span>
      <div className={styles.stepper}>
        <button type="button" className={styles.tool} aria-label={less} disabled={low} onClick={() => onSize(-1)}>
          {letters ? <span className={styles.small}>A</span> : <Minus size={18} />}
        </button>
        <output className="tabular">{text}</output>
        <button type="button" className={styles.tool} aria-label={more} disabled={high} onClick={() => onSize(1)}>
          {letters ? <span className={styles.big}>A</span> : <Plus size={18} />}
        </button>
      </div>
    </div>
  )
  return (
    <div className={styles.settings}>
      <div className={styles.papers}>
        <Choice label={tr.theme} value={look.theme} options={themes} onChange={(theme) => onChange({ theme })} />
      </div>
      <Slide label={tr.bright} value={look.bright} min={dims.min} max={1} step={0.05} text={whole(look.bright)} onChange={(bright) => onChange({ bright })} />
      <Slide label={tr.warm} value={look.warm} min={0} max={1} step={0.1} text={look.warm ? whole(look.warm) : tr.warmNone} onChange={(warm) => onChange({ warm })} />
      {pdf ? (
        <>
          <Choice label={tr.fit} value={look.fit} options={listOf(tr.fits)} onChange={(fit) => onChange(fit === 'real' ? { fit, zoom: 1 } : { fit })} />
          {stepper(tr.zoom, tr.zoomOut, tr.zoomIn, look.fit === 'real' ? whole(look.zoom) : tr.fits[look.fit], look.fit === 'real' && look.zoom <= zooms.min, look.fit === 'real' && look.zoom >= zooms.max)}
          <Choice label={tr.turn} value={look.turn} options={listOf(tr.turns)} onChange={(turn) => onChange({ turn })} />
          {look.fit === 'page' && <Check label={tr.spread} hint={tr.spreadHint} value={look.spread} onChange={(spread) => onChange({ spread })} />}
          <Check label={tr.invert} hint={tr.invertHint} value={look.invert} onChange={(invert) => onChange({ invert })} />
          <Check label={tr.oneHand} hint={tr.oneHandHint} value={look.oneHand} onChange={(oneHand) => onChange({ oneHand })} />
        </>
      ) : fixed ? (
        <p className={styles.hint}>{tr.fixedNote}</p>
      ) : (
        <>
          {stepper(tr.size, tr.smaller, tr.larger, whole(look.size / 100), look.size <= sizes.min, look.size >= sizes.max, true)}
          <Choice label={tr.font} value={look.font} options={fonts} onChange={(font) => onChange({ font })} />
          <Choice label={tr.line} value={look.line} options={listOf(tr.lines)} onChange={(line) => onChange({ line })} />
          <Choice label={tr.margin} value={look.margin} options={listOf(tr.margins)} onChange={(margin) => onChange({ margin })} />
          <Choice label={tr.align} value={look.align} options={listOf(tr.aligns)} onChange={(align) => onChange({ align })} />
          <Choice label={tr.flow} value={look.flow} options={listOf(tr.flows)} onChange={(flow) => onChange({ flow })} />
          {look.flow === 'pages' && (
            <>
              <Choice label={tr.turn} value={look.turn} options={listOf(tr.turns)} onChange={(turn) => onChange({ turn })} />
              <Check label={tr.spread} hint={tr.spreadHint} value={look.spread} onChange={(spread) => onChange({ spread })} />
            </>
          )}
          <button type="button" className={styles.wideButton} onClick={onRoll}>
            <ChevronsDown size={18} aria-hidden="true" /> {tr.roll.region}
          </button>
          <Check label={tr.ruler} hint={tr.rulerHint} value={look.ruler} onChange={(ruler) => onChange({ ruler })} />
          {look.flow === 'pages' && <Check label={tr.oneHand} hint={tr.oneHandHint} value={look.oneHand} onChange={(oneHand) => onChange({ oneHand })} />}
          <Check label={tr.airy} hint={tr.airyHint} value={look.airy} onChange={(airy) => onChange({ airy })} />
        </>
      )}
      <button type="button" className={styles.plain} onClick={() => onChange({ ...usual })}>
        <RotateCcw size={15} aria-hidden="true" /> {tr.reset}
      </button>
      <section className={styles.keys} aria-label={tr.keys}>
        <h3>{tr.keys}</h3>
        <dl>
          {tr.keyList.map(([k, v]) => (
            <div key={k}>
              <dt>
                <kbd>{k}</kbd>
              </dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      </section>
    </div>
  )
}

/** All that was highlighted and written, in the order of the book. */
export function NotesPanel({ notes, title, nameOf, onGo, onEdit, onRemove }: { notes: BookNote[]; title: string; nameOf: (n: BookNote) => string; onGo: (n: BookNote) => void; onEdit: (n: BookNote, el: HTMLElement) => void; onRemove: (n: BookNote) => void }) {
  const tr = t.books.reader
  const [only, setOnly] = useState<NoteColor | null>(null)
  if (!notes.length) return <p className={styles.hint}>{tr.noNotes}</p>
  const used = colors.filter((c) => notes.some((n) => n.color === c))
  const shown = only && used.includes(only) ? notes.filter((n) => n.color === only) : notes
  const copy = () => {
    const out = [`# ${title}`, ...shown.map((n) => [`## ${nameOf(n)}`, `> ${n.quote}`, n.note].filter(Boolean).join('\n\n'))].join('\n\n')
    navigator.clipboard?.writeText(out).then(
      () => toast(tr.notesCopied),
      () => toast(tr.copyFailed),
    )
  }
  return (
    <>
      <div className={styles.notesHead}>
        {used.length > 1 && (
          <div className={styles.filter} role="group" aria-label={tr.filter}>
            {used.map((c) => (
              <button key={c} type="button" style={inkOf(c)} aria-pressed={only === c} aria-label={tr.colors[c]} title={tr.colors[c]} onClick={() => setOnly(only === c ? null : c)} />
            ))}
          </div>
        )}
        <button type="button" className={styles.plain} onClick={copy}>
          <Copy size={15} aria-hidden="true" /> {tr.copyNotes}
        </button>
      </div>
      <ul className={styles.notes}>
        {shown.map((n) => (
          <li key={n.id} style={inkOf(n.color)}>
            <button type="button" onClick={() => onGo(n)}>
              <small>
                {nameOf(n)} · <span className="tabular">{percentText(n.percent)}</span>
              </small>
              <q>{n.quote}</q>
              {n.note && <span className={styles.said}>{n.note}</span>}
            </button>
            <div>
              <button type="button" className={styles.tool} aria-label={n.note ? tr.editNote : tr.writeNote} title={n.note ? tr.editNote : tr.writeNote} onClick={(e) => onEdit(n, e.currentTarget)}>
                <PenLine size={16} />
              </button>
              <button type="button" className={styles.tool} aria-label={tr.removeNote} title={tr.removeNote} onClick={() => onRemove(n)}>
                <Trash2 size={16} />
              </button>
            </div>
          </li>
        ))}
      </ul>
    </>
  )
}

export function ContentsPanel({ lines, here, pdf, marks, times, onGo, onRemove }: { times: string[]; lines: TocLine[]; here: number; pdf: boolean; marks: Bookmark[]; onGo: (to: Target) => void; onRemove: (m: Bookmark) => void }) {
  const tr = t.books.reader
  const current = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    // In braces: recent browsers answer a promise, which is no cleanup.
    void current.current?.scrollIntoView({ block: 'center' })
  }, [])
  const sorted = [...marks].sort((a, b) => a.place - b.place || a.offset - b.offset)
  return (
    <>
      {pdf && <PageField onGo={onGo} />}
      {lines.length === 0 ? (
        <p className={styles.hint}>{tr.noContents}</p>
      ) : (
        <ol className={styles.toc}>
          {lines.map((l, i) => (
            <li key={i}>
              <button ref={i === here ? current : undefined} type="button" style={{ '--depth': Math.min(l.depth, 4) } as CSSProperties} aria-current={i === here ? 'location' : undefined} data-read={i < here || undefined} disabled={l.chapter < 0} onClick={() => onGo({ place: l.chapter, offset: l.offset })}>
                <span>{l.title}</span>
                {pdf && l.chapter >= 0 && <small className="tabular">{l.chapter + 1}</small>}
                {times[i] && <small className="tabular">{times[i]}</small>}
              </button>
            </li>
          ))}
        </ol>
      )}
      <h3 className={styles.sub}>{tr.bookmarks}</h3>
      {sorted.length === 0 ? (
        <p className={styles.hint}>{tr.noBookmarks}</p>
      ) : (
        <ul className={styles.marks}>
          {sorted.map((m) => (
            <li key={m.id}>
              <button type="button" onClick={() => onGo({ place: m.place, offset: m.offset })}>
                <span>{m.label || (pdf ? tr.page(m.place + 1) : tr.chapter(m.place + 1))}</span>
                <small className="tabular">{percentText(m.percent)}</small>
              </button>
              <button type="button" className={styles.tool} aria-label={tr.removeBookmark(m.label)} onClick={() => onRemove(m)}>
                <Trash2 size={16} />
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}

function PageField({ onGo }: { onGo: (to: Target) => void }) {
  const [n, setN] = useState('')
  return (
    <form
      className={styles.query}
      onSubmit={(e) => {
        e.preventDefault()
        const page = Number.parseInt(n, 10)
        if (page > 0) onGo({ place: page - 1 })
      }}
    >
      <input value={n} onChange={(e) => setN(e.target.value)} inputMode="numeric" placeholder={t.books.reader.goTo} aria-label={t.books.reader.goTo} />
    </form>
  )
}

/** Looks through the whole book as one types; a passage chosen is shown on its page. */
export function SearchPanel({ search, nameOf, onShow }: { search: (q: string, signal: AbortSignal) => Promise<Hits & { noText?: boolean }>; nameOf: (h: Hit) => string; onShow: (hits: Hit[], current: Hit | null) => void }) {
  const tr = t.books.reader
  const [q, setQ] = useState('')
  const [got, setGot] = useState<{ q: string; hits: Hit[]; more: boolean; noText?: boolean; failed?: boolean } | null>(null)
  const [at, setAt] = useState(-1)
  const run = useRef(search)
  const show = useRef(onShow)
  useEffect(() => {
    run.current = search
    show.current = onShow
  })
  const asked = q.trim()
  useEffect(() => {
    if (asked.length < 2) return
    const stop = new AbortController()
    const timer = setTimeout(() => {
      run
        .current(asked, stop.signal)
        .then((r) => {
          if (stop.signal.aborted) return
          setAt(-1)
          setGot({ q: asked, ...r })
        })
        .catch(() => !stop.signal.aborted && setGot({ q: asked, hits: [], more: false, failed: true }))
    }, 300)
    return () => {
      clearTimeout(timer)
      stop.abort()
    }
  }, [asked])
  // Leaving the search leaves the text as it was; on a phone the sheet closes to show the passage.
  useEffect(() => () => void (window.innerWidth >= 900 && show.current([], null)), [])
  const fresh = asked.length >= 2 && got?.q === asked ? got : null
  const pick = (i: number) => {
    if (!fresh?.hits[i]) return
    setAt(i)
    onShow(fresh.hits, fresh.hits[i])
  }
  return (
    <>
      <form
        className={styles.query}
        role="search"
        onSubmit={(e) => {
          e.preventDefault()
          if (fresh?.hits.length) pick((at + 1) % fresh.hits.length)
        }}
      >
        <input data-autofocus="" type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr.query} aria-label={tr.query} maxLength={200} />
      </form>
      <p className={styles.hint} role="status">
        {asked.length < 2 ? '' : !fresh ? tr.searching : fresh.failed ? t.books.loadFailed : fresh.noText ? tr.noText : tr.hits(fresh.hits.length, fresh.more)}
      </p>
      {!!fresh?.hits.length && (
        <ol className={styles.hits}>
          {fresh.hits.map((h, i) => (
            <li key={`${h.chapter} ${h.offset}`}>
              <button type="button" aria-current={i === at ? 'true' : undefined} onClick={() => pick(i)}>
                <small>{nameOf(h)}</small>
                <span>
                  {h.before}
                  <mark>{h.match}</mark>
                  {h.after}
                </span>
              </button>
            </li>
          ))}
        </ol>
      )}
    </>
  )
}
