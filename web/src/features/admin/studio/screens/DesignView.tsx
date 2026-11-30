import type { DragEvent, ReactNode } from 'react'
import { Film, Repeat, EyeOff } from 'lucide-react'
import { t } from '../../../../i18n'
import type { Widget, WidgetSpec } from '../model'
import { accepts, bindOf, find, ROOT } from './tree'
import type { Place } from './tree'
import { readSample } from './samples'
import { Around } from './Around'
import styles from './Designer.module.css'

/*
 * The screen as it is being drawn: each block in the look of the clients, with its
 * written texts, its bound values as chips, a repeated element shown three times
 * (the copies fainter). Every block is selectable and can be dragged; while a block
 * is dragged, the places that accept it open between the others.
 */

export type Drag = { kind: string; id?: string } | null

type Props = {
  blocks: Widget[]
  specs: WidgetSpec[]
  selected: string | null
  /** The widget the check points at. */
  faulty?: string
  drag: Drag
  lang: string
  client: 'web' | 'tv'
  /** Where the screen shows (home, nav, title…): what surrounds it is drawn in grey. */
  placement?: string
  assetUrl: (name: string) => string
  onSelect: (id: string | null) => void
  onDragStart: (d: Drag) => void
  onDragEnd: () => void
  onDrop: (at: Place) => void
  /** Example values, to see the screen filled; bound values show as chips without them. */
  samples?: Record<string, unknown> | null
}

const WIDGET = 'application/x-protoflix-widget'

/** A property shown as the client would: a text, an example value, or the chip of its binding. */
function Shown({ v, lang, fallback, scope }: { v: unknown; lang: string; fallback?: string; scope?: Record<string, unknown> }) {
  const b = bindOf(v)
  if (b) {
    const ex = scope ? readSample(b, scope) : undefined
    if (ex !== undefined && ex !== null && typeof ex !== 'object') return <span className={styles.sample}>{String(ex)}</span>
    return <span className={styles.chip}>{b}</span>
  }
  if (typeof v === 'string') return <>{v}</>
  if (typeof v === 'number' || typeof v === 'boolean') return <>{String(v)}</>
  if (v && typeof v === 'object') {
    const o = v as Record<string, string>
    return <>{o[lang] ?? o.fr ?? o.en ?? Object.values(o)[0] ?? ''}</>
  }
  return fallback ? <span className={styles.placeholder}>{fallback}</span> : null
}

export function DesignView(p: Props) {
  const tw = t.server.studio.designer
  const spec = (kind: string) => p.specs.find((s) => s.kind === kind)
  const label = (kind: string) => {
    const l = spec(kind)?.label
    return l?.[p.lang] ?? l?.fr ?? kind
  }

  // A dragged block opens the places of the parents that take it (never into itself).
  const opens = (parent: string) => {
    if (!p.drag) return false
    if (p.drag.id && (parent === p.drag.id || (parent !== ROOT && find(find(p.blocks, p.drag.id)?.children ?? [], parent)))) return false
    return accepts(p.specs, p.blocks, parent).includes(p.drag.kind)
  }

  const slot = (parent: string, index: number, inline?: boolean) =>
    opens(parent) ? (
      <div
        key={`slot-${parent}-${index}`}
        className={styles.slot}
        data-inline={inline || undefined}
        onDragOver={(e) => {
          e.preventDefault()
          e.currentTarget.setAttribute('data-over', '')
        }}
        onDragLeave={(e) => e.currentTarget.removeAttribute('data-over')}
        onDrop={(e) => {
          e.preventDefault()
          e.stopPropagation()
          p.onDrop({ parent, index })
        }}
      >
        <span>{tw.dropHere}</span>
      </div>
    ) : null

  /** The children of a parent, with the places between them. */
  const children = (parent: string, ws: Widget[] | undefined, sc: Record<string, unknown>, inline?: boolean): ReactNode[] => {
    const out: ReactNode[] = []
    ;(ws ?? []).forEach((w, i) => {
      out.push(slot(parent, i, inline))
      out.push(frame(w, sc))
    })
    out.push(slot(parent, (ws ?? []).length, inline))
    return out
  }

  /** With the examples, a widget whose visibility is not met shows faded: it would not show. */
  const hiddenNow = (w: Widget, sc: Record<string, unknown>) => {
    if (!w.visible || !p.samples) return false
    const v = readSample(w.visible.bind, sc)
    const set = Array.isArray(v) ? v.length > 0 : v !== undefined && v !== null && v !== false && v !== '' && v !== 0
    return set === !!w.visible.not
  }

  /** A widget in its frame: selected, dragged, its name on hover; repeated, once per example element (three times without examples). */
  const frame = (w: Widget, sc: Record<string, unknown>): ReactNode => {
    const one = (ghost: boolean, n: number, inner: Record<string, unknown> = sc) => (
      <div
        key={`${w.id}-${n}`}
        className={styles.frame}
        data-kind={w.kind}
        data-selected={(!ghost && p.selected === w.id) || undefined}
        data-faulty={(!ghost && p.faulty === w.id) || undefined}
        data-ghost={ghost || undefined}
        data-hidden={hiddenNow(w, inner) || undefined}
        data-sampled={(ghost && !!p.samples) || undefined}
        draggable={!ghost}
        onDragStart={(e: DragEvent) => {
          e.stopPropagation()
          e.dataTransfer.setData(WIDGET, w.id)
          e.dataTransfer.effectAllowed = 'move'
          p.onDragStart({ kind: w.kind, id: w.id })
        }}
        onDragEnd={p.onDragEnd}
        onClick={(e) => {
          e.stopPropagation()
          if (!ghost) p.onSelect(w.id)
        }}
        aria-hidden={ghost || undefined}
      >
        {!ghost && <span className={styles.tag}>{label(w.kind)}</span>}
        {!ghost && w.visible && (
          <span className={styles.visibleTag} title={tw.visibleTitle}>
            <EyeOff size={11} aria-hidden="true" />
            {w.visible.not ? tw.visibleBadgeNot(w.visible.bind) : tw.visibleBadge(w.visible.bind)}
          </span>
        )}
        {!ghost && w.repeat && (
          <span className={styles.repeat}>
            <Repeat size={11} aria-hidden="true" />
            {tw.repeatBadge(w.repeat.over)}
          </span>
        )}
        {body(w, inner)}
      </div>
    )
    if (!w.repeat) return one(false, 0)
    const list = p.samples ? readSample(w.repeat.over, sc) : undefined
    if (Array.isArray(list) && list.length) {
      const as = w.repeat.as
      return list.slice(0, 6).map((el, i) => one(i > 0, i, { ...sc, [as]: el }))
    }
    return [one(false, 0), one(true, 1), one(true, 2)]
  }

  const prop = (w: Widget, name: string) => w.props?.[name]
  const image = (v: unknown, shape?: string) => {
    // An image with nowhere to come from (a thumbnail without its draft's files) is drawn blank.
    const src = v && typeof v === 'object' && typeof (v as { asset?: unknown }).asset === 'string' ? p.assetUrl((v as { asset: string }).asset) : ''
    if (src) {
      return <img className={styles.art} data-shape={shape} src={src} alt="" />
    }
    return (
      <span className={styles.art} data-shape={shape} data-blank>
        <Film size={18} aria-hidden="true" />
      </span>
    )
  }

  const body = (w: Widget, sc: Record<string, unknown>): ReactNode => {
    const tone = typeof prop(w, 'tone') === 'string' ? (prop(w, 'tone') as string) : undefined
    switch (w.kind) {
      case 'section':
        return (
          <section className={styles.section}>
            {prop(w, 'title') !== undefined && (
              <h3>
                <Shown v={prop(w, 'title')} lang={p.lang} scope={sc} />
              </h3>
            )}
            {prop(w, 'subtitle') !== undefined && (
              <p className={styles.sub}>
                <Shown v={prop(w, 'subtitle')} lang={p.lang} scope={sc} />
              </p>
            )}
            <div className={styles.stack}>{children(w.id, w.children, sc)}</div>
          </section>
        )
      case 'text':
        return (
          <p className={styles.text}>
            <Shown v={prop(w, 'text')} lang={p.lang} scope={sc} fallback="…" />
          </p>
        )
      case 'notice':
        return (
          <div className={styles.notice} data-tone={tone}>
            <Shown v={prop(w, 'text')} lang={p.lang} scope={sc} fallback="…" />
          </div>
        )
      case 'empty':
        return (
          <div className={styles.empty}>
            <strong>
              <Shown v={prop(w, 'title')} lang={p.lang} scope={sc} fallback="…" />
            </strong>
            {prop(w, 'text') !== undefined && (
              <span>
                <Shown v={prop(w, 'text')} lang={p.lang} scope={sc} />
              </span>
            )}
          </div>
        )
      case 'list':
        return <div className={styles.list}>{children(w.id, w.children, sc)}</div>
      case 'row':
        return (
          <div className={styles.row} data-tone={tone}>
            {prop(w, 'image') !== undefined && image(prop(w, 'image'), 'square')}
            <span className={styles.rowText}>
              <strong>
                <Shown v={prop(w, 'title')} lang={p.lang} scope={sc} fallback="…" />
              </strong>
              {prop(w, 'detail') !== undefined && (
                <span>
                  <Shown v={prop(w, 'detail')} lang={p.lang} scope={sc} />
                </span>
              )}
            </span>
            {prop(w, 'value') !== undefined && (
              <span className={styles.value}>
                <Shown v={prop(w, 'value')} lang={p.lang} scope={sc} />
              </span>
            )}
          </div>
        )
      case 'cards': {
        const shape = typeof prop(w, 'shape') === 'string' ? (prop(w, 'shape') as string) : 'poster'
        return (
          <div className={styles.cards} data-shape={shape}>
            {children(w.id, w.children, sc, true)}
          </div>
        )
      }
      case 'card':
        return (
          <div className={styles.card}>
            {image(prop(w, 'image'))}
            {prop(w, 'badge') !== undefined && (
              <span className={styles.badge}>
                <Shown v={prop(w, 'badge')} lang={p.lang} scope={sc} />
              </span>
            )}
            <strong>
              <Shown v={prop(w, 'title')} lang={p.lang} scope={sc} fallback="…" />
            </strong>
            {prop(w, 'subtitle') !== undefined && (
              <span>
                <Shown v={prop(w, 'subtitle')} lang={p.lang} scope={sc} />
              </span>
            )}
          </div>
        )
      case 'stats':
        return <div className={styles.stats}>{children(w.id, w.children, sc, true)}</div>
      case 'stat':
        return (
          <div className={styles.stat} data-tone={tone}>
            <strong>
              <Shown v={prop(w, 'value')} lang={p.lang} scope={sc} fallback="0" />
            </strong>
            <span>
              <Shown v={prop(w, 'label')} lang={p.lang} scope={sc} fallback="…" />
            </span>
          </div>
        )
      case 'actions':
        return <div className={styles.actions}>{children(w.id, w.children, sc, true)}</div>
      case 'button':
        return (
          <span className={styles.button} data-style={typeof prop(w, 'style') === 'string' ? (prop(w, 'style') as string) : 'secondary'}>
            <Shown v={prop(w, 'label')} lang={p.lang} scope={sc} fallback="…" />
          </span>
        )
      case 'form':
        return (
          <div className={styles.form}>
            {children(w.id, w.children, sc)}
            <span className={styles.button} data-style="primary">
              <Shown v={prop(w, 'submit_label')} lang={p.lang} scope={sc} fallback="…" />
            </span>
          </div>
        )
      case 'field': {
        const type = typeof prop(w, 'type') === 'string' ? (prop(w, 'type') as string) : 'text'
        return (
          <label className={styles.field}>
            <span>
              <Shown v={prop(w, 'label')} lang={p.lang} scope={sc} fallback="…" />
              {prop(w, 'required') === true && ' *'}
            </span>
            {type === 'bool' ? (
              <span className={styles.switch} aria-hidden="true" />
            ) : type === 'choice' ? (
              <span className={styles.choices}>{children(w.id, w.children, sc, true)}</span>
            ) : (
              <span className={styles.input}>
                <Shown v={prop(w, 'value')} lang={p.lang} scope={sc} />
              </span>
            )}
          </label>
        )
      }
      case 'choice':
        return (
          <span className={styles.choice}>
            <Shown v={prop(w, 'label')} lang={p.lang} scope={sc} fallback="…" />
          </span>
        )
    }
    return null
  }

  return (
    <div className={styles.device} data-client={p.client} onClick={() => p.onSelect(null)} role="presentation">
      <div className={styles.around} aria-hidden="true">
        <Around placement={p.placement} side="before" />
      </div>
      <div className={styles.screen} data-placed={p.placement && p.placement !== 'nav' ? p.placement : undefined}>
        {p.blocks.length === 0 && !p.drag && <p className={styles.emptyScreen}>{tw.emptyScreen}</p>}
        {children(ROOT, p.blocks, p.samples ?? {})}
      </div>
      <div className={styles.around} aria-hidden="true">
        <Around placement={p.placement} side="after" />
      </div>
    </div>
  )
}
