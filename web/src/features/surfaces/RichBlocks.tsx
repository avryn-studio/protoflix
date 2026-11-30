import { LoaderCircle, Search as SearchIcon, Upload, X } from 'lucide-react'
import { createElement, useEffect, useRef, useState } from 'react'
import type { CSSProperties, DragEvent, FormEvent } from 'react'
import { Button } from '../../design/primitives/Button'
import { Select } from '../../design/primitives/Field'
import { Segmented } from '../../design/primitives/Segmented'
import { toast } from '../../design/primitives/toast'
import { formatNumber, t } from '../../i18n'
import { accentHue, iconOf, toneLabel } from './icons'
import { ActionButtons, Bar, MetaView, Thumb } from './parts'
import type { Run } from './parts'
import { patched } from './surfaces'
import type { LiveMap } from './surfaces'
import type { Ctx } from './SurfaceBlocks'
import type { Block, ChartBlock, FeatureBlock, FileValue, HeaderBlock, InputBlock, SearchBlock, TabsBlock } from './types'
import styles from './Surfaces.module.css'

/*
 * The blocks of version 2 (ADR 0030): a page's head, a featured card, tabs,
 * a search, a one-line form, a curve. Drawn as the site's own pages are
 * (the Downloads page's head, the home's top card), never as a generic form.
 */

const hueStyle = (hue?: string) => (hue ? ({ '--hue': hue } as CSSProperties) : undefined)

/** A page's head: its mark, title, actions, and its figures, the first one large. */
export function HeaderView({ b, run, busy, live, level }: { b: HeaderBlock; run: Run; busy: boolean; live: LiveMap; level: 1 | 2 }) {
  const H = level === 1 ? 'h1' : 'h2'
  const stats = (b.stats ?? []).map((x) => patched(x, live))
  return (
    <section className={styles.header} style={hueStyle(accentHue(b.accent))} data-art={b.art ? '' : undefined}>
      {b.art && (
        <span className={styles.headerArt} aria-hidden="true">
          <Thumb url={b.art.url} />
        </span>
      )}
      <div className={styles.headerTop}>
        {b.icon && (
          <span className={styles.pageMark} aria-hidden="true">
            {createElement(iconOf(b.icon), { size: 24, strokeWidth: 1.8 })}
          </span>
        )}
        <span className={styles.headerTitles}>
          <H className={styles.headerTitle}>{b.title}</H>
          {b.subtitle && <span className={styles.headerSub}>{b.subtitle}</span>}
        </span>
        <ActionButtons actions={b.actions} run={run} busy={busy} className={styles.headerActions} />
      </div>
      {stats.length > 0 && (
        <dl className={styles.headerStats}>
          {stats.map((x, i) => (
            <div key={x.id ?? `${x.label}-${i}`} className={styles.headerStat} data-lead={i === 0 || undefined} data-tone={toneLabel(x.tone)}>
              <dd className="tabular">{x.value}</dd>
              <dt>
                {i === 0 && x.live && <span className={styles.pulse} aria-hidden="true" />}
                {x.label}
              </dt>
            </div>
          ))}
        </dl>
      )}
    </section>
  )
}

/** A large card, as the home's top: its backdrop, its poster, where it stands, what to do. */
export function FeatureView({ b: raw, run, busy, live, level }: { b: FeatureBlock; run: Run; busy: boolean; live: LiveMap; level: number }) {
  const b = patched(raw, live)
  const H = level === 1 ? 'h2' : 'h3'
  return (
    <article className={styles.feature} data-tone={toneLabel(b.tone)}>
      {b.art && (
        <span className={styles.featureArt} aria-hidden="true">
          <Thumb url={b.art.url} />
        </span>
      )}
      <div className={styles.featureBody}>
        {b.media && (
          <span className={styles.featurePoster} data-shape={b.media.shape}>
            <Thumb url={b.media.image.url} shape={b.media.shape} />
          </span>
        )}
        <div className={styles.featureText}>
          {b.badge && <span className={styles.featureBadge}>{b.badge}</span>}
          <H className={styles.featureTitle}>
            {/* The whole card opens it; the actions stay above. */}
            {b.action ? (
              <button className={styles.featureHit} onClick={() => run(b.action!)}>
                {b.title}
              </button>
            ) : (
              b.title
            )}
          </H>
          {b.subtitle && <p className={styles.featureSub}>{b.subtitle}</p>}
          {b.text && <p className={styles.featureLead}>{b.text}</p>}
          {b.progress !== undefined && <Bar value={b.progress} tone={b.tone} label={b.progress_label} />}
          <MetaView meta={b.meta} />
          <ActionButtons actions={b.actions} run={run} busy={busy} className={styles.featureActions} />
        </div>
      </div>
    </article>
  )
}

/** A choice that sets a parameter of the page: the page is read again with it. */
export function TabsView({ b, value, setParam }: { b: TabsBlock; value?: string; setParam: (k: string, v?: string) => void }) {
  return (
    <div className={styles.tabs}>
      <Segmented
        label={b.items.map((x) => x.label).join(', ')}
        value={value ?? b.selected}
        onChange={(v) => setParam(b.param, v)}
        options={b.items.map((x) => ({ id: x.value, label: x.label, count: x.badge, icon: x.icon ? createElement(iconOf(x.icon), { size: 14 }) : undefined }))}
      />
    </div>
  )
}

/** A search: the page is read again with the query, at rest or on Enter; its results are the next blocks. */
export function SearchView({ b, value, setParam, pending }: { b: SearchBlock; value?: string; setParam: (k: string, v?: string) => void; pending: boolean }) {
  const [q, setQ] = useState(value ?? b.value ?? '')
  const timer = useRef(0)
  const min = b.min_length ?? 2
  const ts = t.catalog.surfaces
  useEffect(() => () => window.clearTimeout(timer.current), [])
  const send = (v: string) => {
    const s = v.trim()
    if (!s) setParam(b.param, undefined)
    else if (s.length >= min) setParam(b.param, s)
  }
  const change = (v: string) => {
    setQ(v)
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => send(v), b.debounce_ms ?? 500)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    window.clearTimeout(timer.current)
    send(q)
  }
  const short = q.trim().length > 0 && q.trim().length < min
  return (
    <form role="search" className={styles.search} onSubmit={submit}>
      {pending ? <LoaderCircle size={18} className={`${styles.searchIcon} ${styles.turning}`} aria-hidden="true" /> : <SearchIcon size={18} className={styles.searchIcon} aria-hidden="true" />}
      <input
        type="search"
        className={styles.searchInput}
        value={q}
        placeholder={b.placeholder}
        aria-label={b.placeholder ?? ts.search}
        aria-describedby={short ? `${b.param}-min` : undefined}
        maxLength={200}
        enterKeyHint="search"
        onChange={(e) => change(e.target.value)}
      />
      {short && (
        <span id={`${b.param}-min`} className={styles.searchHint}>
          {ts.searchMin(min)}
        </span>
      )}
      {q && (
        <button type="button" className={styles.searchClear} aria-label={ts.searchClear} onClick={() => change('')}>
          <X size={16} aria-hidden="true" />
        </button>
      )}
    </form>
  )
}

const MiB = 1024 * 1024
const extOf = (name: string) => (name.match(/\.[^.]+$/)?.[0] ?? '').toLowerCase()

/** Reads a file as the action sends it: its name, its bytes in base64. */
function readFile(f: File): Promise<FileValue> {
  return new Promise((resolve, reject) => {
    const r = new FileReader()
    r.onload = () => resolve({ name: f.name, data_base64: String(r.result).replace(/^data:[^,]*,/, '') })
    r.onerror = () => reject(r.error)
    r.readAsDataURL(f)
  })
}

/** A one-line form: a link or a file, an optional choice (the library), one button. */
export function InputView({ b, run, busy }: { b: InputBlock; run: Run; busy: boolean }) {
  const ts = t.catalog.surfaces
  const f = b.field
  const choice = b.choice && (!b.choice.clients || b.choice.clients.includes('web')) ? b.choice : undefined
  const [text, setText] = useState(f.type === 'file' ? '' : String(f.value ?? ''))
  const [file, setFile] = useState<FileValue | null>(null)
  const [picked, setPicked] = useState(String(choice?.value ?? choice?.choices?.[0]?.value ?? ''))
  const [drag, setDrag] = useState(false)
  const isFile = f.type === 'file'
  const max = Math.min(f.max_bytes ?? 2 * MiB, 2 * MiB)

  const take = async (x: File | undefined) => {
    if (!x) return
    if (f.accept?.length && !f.accept.includes(extOf(x.name))) return toast(ts.fileType(f.accept.join(', ')))
    if (x.size > max) return toast(ts.fileTooBig(formatNumber(max / MiB, 1)))
    try {
      setFile(await readFile(x))
    } catch {
      toast(ts.fileUnreadable)
    }
  }
  const drop = (e: DragEvent) => {
    e.preventDefault()
    setDrag(false)
    void take(e.dataTransfer.files[0])
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (isFile && !file) return
    const value = isFile ? file : f.type === 'int' ? Number(text) : text
    run(b.submit.action, { [f.key]: value, ...(choice ? { [choice.key]: picked } : {}) }, () => {
      setText('')
      setFile(null)
    })
  }

  return (
    <form
      className={styles.input}
      data-drag={drag || undefined}
      data-ready={(isFile ? !!file : !!text.trim()) || undefined}
      onSubmit={submit}
      {...(isFile ? { onDragOver: (e: DragEvent) => (e.preventDefault(), setDrag(true)), onDragLeave: () => setDrag(false), onDrop: drop } : {})}
    >
      {isFile ? (
        <label className={styles.fileZone}>
          <Upload size={18} aria-hidden="true" />
          <span className={styles.fileText}>
            <b>{file ? file.name : f.label}</b>
            <small>{file ? ts.fileChange : ts.fileChoose(f.accept?.join(', ') ?? '')}</small>
          </span>
          <input type="file" className={styles.fileInput} accept={f.accept?.join(',')} aria-label={f.label} onChange={(e) => void take(e.target.files?.[0])} />
        </label>
      ) : (
        <input
          className={styles.inputField}
          type={f.type === 'int' ? 'number' : 'text'}
          value={text}
          placeholder={f.placeholder ?? f.label}
          aria-label={f.label}
          required={f.required}
          maxLength={f.max_length ?? 200}
          onChange={(e) => setText(e.target.value)}
        />
      )}
      {choice && (
        <Select className={styles.inputChoice} aria-label={choice.label} value={picked} onChange={(e) => setPicked(e.target.value)}>
          {(choice.choices ?? []).map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </Select>
      )}
      <Button type="submit" variant="contrast" busy={busy} disabled={isFile ? !file : !text.trim()}>
        {b.submit.label}
      </Button>
    </form>
  )
}

/** A smooth curve through the points, in a 100 × h box. */
function curve(values: number[], h: number) {
  if (values.length < 2) return { line: '', area: '', last: [100, h] as const }
  const max = Math.max(1e-9, ...values) * 1.15
  const pts = values.map((v, i) => [(i / (values.length - 1)) * 100, h - (Math.max(0, v) / max) * (h - 4) - 2] as const)
  let line = `M${pts[0][0]},${pts[0][1]}`
  for (let i = 1; i < pts.length; i++) {
    const [x0, y0] = pts[i - 1]
    const [x1, y1] = pts[i]
    const cx = (x0 + x1) / 2
    line += ` C${cx},${y0} ${cx},${y1} ${x1},${y1}`
  }
  return { line, area: `${line} L100,${h} L0,${h} Z`, last: pts[pts.length - 1] }
}

/** A short curve, the latest value last: the rate of the last minutes. */
export function ChartView({ b: raw, live }: { b: ChartBlock; live: LiveMap }) {
  const b = patched(raw, live)
  const H = 64
  const { line, area } = curve(b.points, H)
  const value = b.value ?? (b.points.length ? `${formatNumber(b.points[b.points.length - 1], 1)} ${b.unit ?? ''}`.trim() : '')
  return (
    <figure className={styles.chart} style={hueStyle(accentHue(b.accent))} role="img" aria-label={value ? `${b.label} : ${value}` : b.label}>
      <figcaption className={styles.chartHead}>
        <span className={styles.chartLabel}>
          {b.live && <span className={styles.pulse} aria-hidden="true" />}
          {b.label}
        </span>
        {value && <span className={`${styles.chartValue} tabular`}>{value}</span>}
      </figcaption>
      <svg className={styles.chartSvg} viewBox={`0 0 100 ${H}`} preserveAspectRatio="none" aria-hidden="true">
        <path d={area} className={styles.chartArea} />
        <path d={line} className={styles.chartLine} vectorEffect="non-scaling-stroke" />
      </svg>
    </figure>
  )
}

/** A block of version 2, as the page's blocks call it. */
export function RichBlock({ b, ctx, depth }: { b: Block; ctx: Ctx; depth: number }) {
  switch (b.type) {
    case 'header':
      return <HeaderView b={b} run={ctx.run} busy={ctx.busy} live={ctx.live} level={ctx.heading && depth === 1 ? 1 : 2} />
    case 'feature':
      return <FeatureView b={b} run={ctx.run} busy={ctx.busy} live={ctx.live} level={depth} />
    case 'tabs':
      return <TabsView b={b} value={ctx.params[b.param]} setParam={ctx.setParam} />
    case 'search':
      return <SearchView b={b} value={ctx.params[b.param]} setParam={ctx.setParam} pending={ctx.pending} />
    case 'input':
      return <InputView b={b} run={ctx.run} busy={ctx.busy} />
    case 'chart':
      return <ChartView b={b} live={ctx.live} />
    default:
      return null
  }
}
