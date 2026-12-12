import { AlertTriangle, ArrowRight, Check, Info, LoaderCircle, Sparkles } from 'lucide-react'
import { createElement, lazy, Suspense, useCallback, useId, useState } from 'react'
import type { CSSProperties, FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Field as FieldBox, Select, TextInput } from '../../design/primitives/Field'
import { Skeleton } from '../../design/primitives/Skeleton'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { playerPath, titlePath } from '../../lib/routes'
import { t } from '../../i18n'
import { hueOf, iconOf, surfaceIcon, toneLabel } from './icons'
import { ActionButtons, Bar, MetaView, RowPicture, Thumb } from './parts'
import type { Run } from './parts'
import { originText } from './origin'
import { drawable, invokeAction, patched, surfacePath, surfaceQuery, useLive, useModuleOrigin, useSurface } from './surfaces'
import type { LiveMap } from './surfaces'
import type { Action, Block, Button as ButtonDef, CardItem, Context, Field, FormBlock, Invoke, ListItem, Params, Tone } from './types'
import styles from './Surfaces.module.css'

// The blocks of version 2 come in their own chunk, with the first page that has one.
const Rich = lazy(() => import('./RichBlocks').then((m) => ({ default: m.RichBlock })))

/*
 * The blocks of a module surface (ADR 0030), drawn in the site's own design
 * (DESIGN.md): the module says what it shows, never how. A tone is always
 * said in words by the module; the colour only adds to them.
 */


/** Whose screen it is (audit V1, 5.3): on every page, row, window and form of a module. */
export function ModuleOrigin({ module }: { module: string }) {
  return <span className={styles.origin}>{originText(useModuleOrigin(module))}</span>
}

/* ---------- Running an action ---------- */

type Where = { module: string; surface: string; params?: Params; context?: Context; refresh: () => void }

/**
 * What a click does: open a title, play it, open another page of the same
 * module, or call the module through the server (confirmed first when it
 * asks, then its answer: a notice, a refresh, a page, a title, a form).
 */
function useRunner(where: Where) {
  const navigate = useNavigate()
  const [confirming, setConfirming] = useState<{ action: Invoke; values?: Record<string, unknown>; done?: () => void } | null>(null)
  const [form, setForm] = useState<FormBlock | null>(null)
  const [busy, setBusy] = useState(false)

  const call = async (a: Invoke, values?: Record<string, unknown>, done?: () => void) => {
    setBusy(true)
    try {
      const r = await invokeAction(where.module, where.surface, a.action, { params: { ...where.params, ...a.params }, values, context: where.context })
      setForm(null)
      done?.()
      if (r.type === 'toast') toast(r.text)
      else if (r.type === 'refresh') where.refresh()
      else if (r.type === 'open_surface') navigate(surfacePath(where.module, r.surface, r.params), { viewTransition: true })
      else if (r.type === 'open_item') navigate(titlePath(r.item_id), { viewTransition: true })
      else if (r.type === 'form') setForm(r.form)
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
    }
  }

  const run: Run = (a: Action, values?: Record<string, unknown>, done?: () => void) => {
    if (a.type === 'open_item') return navigate(titlePath(a.item_id), { viewTransition: true })
    if (a.type === 'play') return navigate(playerPath(a.item_id))
    if (a.type === 'open_surface') return navigate(surfacePath(where.module, a.surface, a.params), { viewTransition: true })
    // A destructive action always asks first, in the module's words or the site's.
    if (a.confirm || a.destructive) return setConfirming({ action: a, values, done })
    void call(a, values, done)
  }

  const dialogs = (
    <>
      {confirming && (
        <Confirm
          module={where.module}
          question={confirming.action.confirm ?? t.catalog.surfaces.sure}
          destructive={!!confirming.action.destructive}
          busy={busy}
          onCancel={() => setConfirming(null)}
          onYes={() => {
            const c = confirming
            setConfirming(null)
            void call(c.action, c.values, c.done)
          }}
        />
      )}
      {form && (
        <Dialog label={form.submit.label} onClose={() => setForm(null)} dismissable={!busy}>
          <div className={styles.dialog}>
            <ModuleOrigin module={where.module} />
            <FormView f={form} busy={busy} onSubmit={(values) => void call(form.submit.action, values)} />
          </div>
        </Dialog>
      )}
    </>
  )
  return { run, busy, dialogs }
}

function Confirm({
  module,
  question,
  destructive,
  busy,
  onCancel,
  onYes,
}: {
  module: string
  question: string
  destructive: boolean
  busy: boolean
  onCancel: () => void
  onYes: () => void
}) {
  const head = useId()
  const ts = t.catalog.surfaces
  return (
    <Dialog labelledBy={head} onClose={onCancel} dismissable={!busy}>
      <div className={styles.dialog}>
        <h2 id={head}>{question}</h2>
        {/* The module's words, never the site's: it says whose they are. */}
        <ModuleOrigin module={module} />
        <footer>
          <Button variant="ghost" onClick={onCancel} data-autofocus>
            {t.common.cancel}
          </Button>
          <Button variant={destructive ? 'danger' : 'contrast'} busy={busy} onClick={onYes}>
            {ts.confirm}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}

/* ---------- The blocks ---------- */

/** The mark of a row without a picture: its state, drawn; the words stay the module's. */
function StateMark({ tone }: { tone?: Tone }) {
  const Icon = tone === 'ok' ? Check : tone === 'error' || tone === 'warning' ? AlertTriangle : tone === 'progress' ? LoaderCircle : null
  return (
    <span className={styles.mark} data-tone={toneLabel(tone)} aria-hidden="true">
      {Icon ? <Icon size={16} className={tone === 'progress' ? styles.turning : undefined} /> : <span className={styles.dot} />}
    </span>
  )
}

function Row({ item: raw, ctx, order }: { item: ListItem; ctx: Ctx; order: number }) {
  const item = patched(raw, ctx.live)
  const run = ctx.run
  const body = (
    <>
      {item.media || item.image ? <RowPicture media={item.media} url={item.image?.url} /> : <StateMark tone={item.tone} />}
      <span className={styles.rowText}>
        <span className={styles.rowTitle}>{item.title}</span>
        {item.detail && <span className={styles.rowDetail}>{item.detail}</span>}
        {item.progress !== undefined && <Bar value={item.progress} tone={item.tone} label={item.progress_label} />}
        <MetaView meta={item.meta} />
      </span>
      <span className={styles.rowEnd}>
        {item.value && <span className={`${styles.rowValue} tabular`}>{item.value}</span>}
        {item.action && <ArrowRight size={16} className={styles.rowGo} aria-hidden="true" />}
      </span>
    </>
  )
  return (
    <li className={styles.row} data-tone={toneLabel(item.tone)} data-actions={item.actions?.length ? '' : undefined} style={{ '--i': Math.min(order, 12) } as CSSProperties}>
      {item.action ? (
        <button className={styles.rowMain} onClick={() => run(item.action!)}>
          {body}
        </button>
      ) : (
        <div className={styles.rowMain}>{body}</div>
      )}
      <ActionButtons actions={item.actions} run={run} busy={ctx.busy} compact={(item.actions?.length ?? 0) > 1} className={styles.rowEndActions} />
    </li>
  )
}

function Card({ item: raw, shape, ctx, order }: { item: CardItem; shape: 'poster' | 'wide' | 'square'; ctx: Ctx; order: number }) {
  const item = patched(raw, ctx.live)
  const run = ctx.run
  const url = item.media?.image.url ?? item.image?.url
  const body = (
    <>
      <span className={styles.cardArt} data-shape={shape}>
        {url ? <Thumb url={url} shape={shape} /> : <span className={styles.cardBlank} aria-hidden="true" />}
        {item.badge && (
          <span className={styles.badge} data-tone={toneLabel(item.tone)}>
            {item.badge}
          </span>
        )}
        {item.progress !== undefined && <Bar value={item.progress} tone={item.tone} />}
      </span>
      <span className={styles.cardTitle}>{item.title}</span>
      {item.subtitle && <span className={styles.cardSub}>{item.subtitle}</span>}
      {item.progress_label && <span className={`${styles.cardSub} tabular`}>{item.progress_label}</span>}
      <MetaView meta={item.meta} />
    </>
  )
  return (
    <li className={styles.card} style={{ '--i': Math.min(order, 12) } as CSSProperties}>
      {item.action ? (
        <button className={styles.cardMain} onClick={() => run(item.action!)}>
          {body}
        </button>
      ) : (
        <div className={styles.cardMain}>{body}</div>
      )}
      {/* Over the picture, as the site's posters: shown on hover and focus, always on touch. */}
      <ActionButtons actions={item.actions} run={run} busy={ctx.busy} compact className={styles.cardActions} />
    </li>
  )
}

function Buttons({ items, run, busy }: { items: ButtonDef[]; run: Run; busy: boolean }) {
  return (
    <div className={styles.actions}>
      {items.map((b, i) => {
        const Icon = iconOf(b.icon)
        const variant = b.style === 'primary' ? 'contrast' : b.style === 'selected' ? 'subtle' : 'secondary'
        return (
          <Button
            key={`${b.label}-${i}`}
            variant={variant}
            size="sm"
            icon={b.icon ? <Icon size={15} /> : undefined}
            aria-pressed={b.style === 'selected' ? true : undefined}
            data-selected={b.style === 'selected' || undefined}
            className={styles.button}
            disabled={busy && b.action.type === 'invoke'}
            onClick={() => run(b.action)}
          >
            {b.label}
          </Button>
        )
      })}
    </div>
  )
}

/** A form of the module: every value sent at once, with its submit. */
function FormView({ f, busy, onSubmit }: { f: FormBlock; busy: boolean; onSubmit: (values: Record<string, unknown>) => void }) {
  const [values, setValues] = useState<Record<string, unknown>>(() => Object.fromEntries(f.fields.map((x) => [x.key, x.value ?? (x.type === 'bool' ? false : x.type === 'int' ? (x.min ?? 0) : '')])))
  const set = (k: string, v: unknown) => setValues((s) => ({ ...s, [k]: v }))
  const send = (e: FormEvent) => {
    e.preventDefault()
    onSubmit(values)
  }
  return (
    <form className={styles.form} onSubmit={send}>
      {f.fields.map((x) => (
        <FormField key={x.key} x={x} value={values[x.key]} onChange={(v) => set(x.key, v)} />
      ))}
      <div className={styles.formFoot}>
        <Button type="submit" variant="contrast" busy={busy}>
          {f.submit.label}
        </Button>
      </div>
    </form>
  )
}

function FormField({ x, value, onChange }: { x: Field; value: unknown; onChange: (v: unknown) => void }) {
  if (x.type === 'bool')
    return (
      <div className={styles.boolField}>
        <span>
          <b>{x.label}</b>
          {x.help && <small>{x.help}</small>}
        </span>
        <Switch label={x.label} checked={!!value} onChange={onChange} />
      </div>
    )
  return (
    <FieldBox label={x.label} hint={x.help}>
      {x.type === 'choice' ? (
        <Select value={String(value ?? '')} onChange={(e) => onChange(e.target.value)}>
          {(x.choices ?? []).map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </Select>
      ) : x.type === 'int' ? (
        <TextInput type="number" inputMode="numeric" min={x.min} max={x.max} required={x.required} value={String(value ?? '')} onChange={(e) => onChange(e.target.value === '' ? null : Number(e.target.value))} />
      ) : (
        <TextInput required={x.required} maxLength={x.max_length ?? 200} value={String(value ?? '')} onChange={(e) => onChange(e.target.value)} />
      )}
    </FieldBox>
  )
}

/** What every block of a page may need: run an action, the direct, the page's parameters. */
export type Ctx = {
  run: Run
  busy: boolean
  live: LiveMap
  params: Params
  setParam: (key: string, value?: string) => void
  /** A page read again with new parameters (a tab, a search) and not here yet. */
  pending: boolean
  /** The page's own title level: its header is its h1. */
  heading: boolean
}

/** The blocks of a page, drawn: also the preview of the editor of described modules (ADR 0038). */
export function Blocks({ blocks, ctx, depth }: { blocks: Block[] | undefined; ctx: Ctx; depth: number }) {
  const ts = t.catalog.surfaces
  const { run, busy } = ctx
  return (
    <>
      {drawable(blocks, depth).map((d, i) => {
        if (d.kind === 'update')
          return (
            <p key={i} className={styles.notice} data-tone="neutral">
              <Info size={16} aria-hidden="true" />
              {ts.update}
            </p>
          )
        const b = d.block
        switch (b.type) {
          case 'section': {
            const H = depth === 1 ? 'h2' : 'h3'
            return (
              <section key={i} className={styles.section} data-depth={depth}>
                <header>
                  <H>{b.title}</H>
                  {b.subtitle && <p>{b.subtitle}</p>}
                </header>
                <Blocks blocks={b.blocks} ctx={ctx} depth={depth + 1} />
              </section>
            )
          }
          case 'list':
            return (
              <ul key={i} className={styles.list}>
                {b.items.map((x, j) => (
                  <Row key={x.id} item={x} ctx={ctx} order={j} />
                ))}
              </ul>
            )
          case 'cards':
            return (
              <ul key={i} className={styles.cards} data-shape={b.shape}>
                {b.items.map((x, j) => (
                  <Card key={x.id} item={x} shape={b.shape} ctx={ctx} order={j} />
                ))}
              </ul>
            )
          case 'stats':
            return (
              <dl key={i} className={styles.stats}>
                {b.items.map((x0, j) => {
                  const x = patched(x0, ctx.live)
                  return (
                  <div key={x.id ?? `${x.label}-${j}`} className={styles.stat} data-tone={toneLabel(x.tone)} style={{ '--i': j } as CSSProperties}>
                    <dt>{x.label}</dt>
                    <dd className="tabular">{x.value}</dd>
                  </div>
                  )
                })}
              </dl>
            )
          case 'text':
            return (
              <p key={i} className={styles.text}>
                {b.text}
              </p>
            )
          case 'actions':
            return <Buttons key={i} items={b.items} run={run} busy={busy} />
          case 'form':
            return <FormView key={i} f={b} busy={busy} onSubmit={(values) => run(b.submit.action, values)} />
          case 'empty':
            return <EmptyState key={i} icon={Sparkles} title={b.title} text={b.text} />
          case 'notice':
            return (
              <p key={i} className={styles.notice} data-tone={b.tone ?? 'neutral'}>
                {/* The mark says the tone: a warning triangle only for what warns. */}
                {b.tone === 'ok' ? <Check size={16} aria-hidden="true" /> : b.tone === 'warning' || b.tone === 'error' ? <AlertTriangle size={16} aria-hidden="true" /> : <Info size={16} aria-hidden="true" />}
                {b.text}
              </p>
            )
          default:
            return (
              <Suspense key={i} fallback={null}>
                <Rich b={b} ctx={ctx} depth={depth} />
              </Suspense>
            )
        }
      })}
    </>
  )
}

/** The blocks; a first section named as what is written above gives its own blocks, without its title. */
const titled = (blocks: Block[], under?: string): Block[] => {
  const [first, ...rest] = blocks
  // i18n-ignore: a block's type
  return under && first?.type === 'section' && first.title === under && !first.subtitle ? [...first.blocks, ...rest] : blocks
}

/** One surface, read and kept fresh while it is on screen, its blocks drawn. */
export function Surface({
  module,
  name,
  params: given,
  onParams,
  context,
  heading,
  icon,
  iconPaths,
  compact,
  under,
}: {
  module: string
  name: string
  params?: Params
  /** Where a tab or a search writes the page's parameters (its address); else they stay here. */
  onParams?: (p: Params) => void
  context?: Context
  heading?: boolean
  icon?: string
  /** The module's own drawing of it (ADR 0058). */
  iconPaths?: string[]
  compact?: boolean
  /** The title already written above it: a first section of the same name does not say it again. */
  under?: string
}) {
  const [own, setOwn] = useState<Params>({})
  const params = onParams ? (given ?? {}) : { ...given, ...own }
  const setParam = (key: string, value?: string) => {
    const next = { ...params }
    if (value === undefined) delete next[key]
    else next[key] = value
    if (onParams) onParams(next)
    else setOwn(next)
  }
  const snap = useSurface(module, name, params, context)
  const { refresh } = snap
  const reload = useCallback(() => void refresh().catch(() => {}), [refresh])
  const runner = useRunner({ module, surface: name, params, context, refresh: reload })
  // While a tab or a search reads the page again, the last one stays (and the search keeps its focus).
  const [shown, setShown] = useState(snap.data)
  if (snap.data && snap.data !== shown) setShown(snap.data)
  const page = (snap.data ?? shown)?.page
  const live = useLive(module, name, surfaceQuery(params, context), snap.data?.page, reload)
  const ts = t.catalog.surfaces
  if (!page) {
    if (snap.status === 'error')
      return (
        <p className={styles.notice} data-tone="warning">
          <AlertTriangle size={16} aria-hidden="true" />
          {ts.failed}
        </p>
      )
    return (
      <div aria-busy="true" className={styles.loading}>
        <Skeleton height={compact ? 40 : 64} count={compact ? 1 : 3} />
      </div>
    )
  }
  return (
    <div className={styles.surface} data-compact={compact || undefined} style={{ '--hue': hueOf(module) } as CSSProperties}>
      {/* A page with its own header (version 2) has its title there. */}
      {heading && page.title && !page.blocks.some((b) => b.type === 'header') && (
        <header className={styles.pageHead}>
          <span className={styles.pageMark} aria-hidden="true">
            {createElement(surfaceIcon(icon, iconPaths), { size: 24, strokeWidth: 1.8 })}
          </span>
          <h1 className={styles.pageTitle}>{page.title}</h1>
        </header>
      )}
      {heading && <ModuleOrigin module={module} />}
      {page.stale && <p className={styles.stale}>{ts.stale}</p>}
      <Blocks
        blocks={titled(page.blocks as Block[], under)}
        ctx={{ run: runner.run, busy: runner.busy, live, params, setParam, pending: !snap.data, heading: !!heading }}
        depth={1}
      />
      {runner.dialogs}
    </div>
  )
}
