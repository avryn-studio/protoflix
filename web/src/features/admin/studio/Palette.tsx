import { useEffect, useRef, useState } from 'react'
import { X } from 'lucide-react'
import { CardSheet } from './CardSheet'
import { familyIcon, familyOf, hueOf } from './families'
import type { CardDoc } from './families'
import { Floating } from './Floating'
import type { Anchor } from './Floating'
import { t } from '../../../i18n'
import { label, search } from './model'
import { typeKind, typeLabel } from './pins'
import type { Card, Graph, Variable } from './model'
import styles from './Studio.module.css'

/*
 * The cards that can be added, by family, with a search; then what the module
 * declares beside its cards: variables and functions.
 */

const families = ['event', 'flow', 'data', 'network', 'storage', 'settings', 'interface', 'log', 'function']

export function Palette({
  cards,
  locale,
  inFunction,
  docs,
  onAdd,
}: {
  cards: Card[]
  locale: string
  inFunction: boolean
  docs: Record<string, CardDoc> | null
  onAdd: (c: Card) => void
}) {
  const ts = t.server.studio
  const [query, setQuery] = useState('')
  // The sheet of the card the pointer stays on (or the keyboard is on), beside the list.
  const [sheet, setSheet] = useState<{ card: Card; anchor: Anchor } | null>(null)
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  const show = (card: Card, el: Element, wait: number) => {
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => {
      const r = el.getBoundingClientRect()
      setSheet({ card, anchor: { x: r.left, y: r.top, w: r.width, h: r.height } })
    }, wait)
  }
  const hide = () => {
    window.clearTimeout(timer.current)
    setSheet(null)
  }
  // Leaving a card for its sheet keeps the sheet; leaving the sheet closes it.
  const hideSoon = () => {
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setSheet(null), 220)
  }
  const usable = cards.filter((c) => !c.only || (c.only === 'function') === inFunction)
  const found = search(usable, query, locale, docs)
  return (
    <nav className={styles.palette} aria-label={ts.palette.title}>
      <input
        type="search"
        className={styles.search}
        value={query}
        onChange={(e) => setQuery(e.target.value)}
        placeholder={ts.palette.search}
        aria-label={ts.palette.search}
      />
      <div className={styles.paletteList}>
        {families.map((f) => {
          const list = found.filter((c) => c.family === f)
          if (!list.length) return null
          return (
            <section key={f}>
              <h3 className={styles.family}>{ts.families[f as keyof typeof ts.families] ?? f}</h3>
              <ul>
                {list.map((c) => {
                  const Icon = familyIcon[familyOf(c)]
                  return (
                    <li key={c.kind}>
                      <button
                        type="button"
                        className={styles.cardButton}
                        /* i18n-ignore: CSS values */
                        style={{ ['--hue' as string]: hueOf(familyOf(c)) }}
                        draggable
                        onDragStart={(e) => {
                          hide()
                          e.dataTransfer.setData('application/x-protoflix-card', c.kind)
                          e.dataTransfer.effectAllowed = 'copy'
                        }}
                        onClick={() => onAdd(c)}
                        onPointerEnter={(e) => show(c, e.currentTarget, 600)}
                        onPointerLeave={hideSoon}
                        onFocus={(e) => e.currentTarget.matches(':focus-visible') && show(c, e.currentTarget, 300)}
                        onBlur={hide}
                        aria-description={docs?.[c.kind]?.what ?? (label(c.help, locale) || undefined)}
                      >
                        <span className={styles.cardIcon} aria-hidden="true">
                          <Icon size={13} />
                        </span>
                        <span className={styles.cardName}>{label(c.label, locale)}</span>
                      </button>
                    </li>
                  )
                })}
              </ul>
            </section>
          )
        })}
        {!found.length && <p className={styles.help}>{ts.palette.nothing}</p>}
      </div>
      {sheet && (
        <Floating anchor={sheet.anchor} side="right" kind="sheet" gap={16} interactive onPointerEnter={() => window.clearTimeout(timer.current)} onPointerLeave={hide}>
          <CardSheet card={sheet.card} doc={docs?.[sheet.card.kind]} locale={locale} />
        </Floating>
      )}
    </nav>
  )
}

const types = ['text', 'number', 'bool', 'date', 'record', 'json', 'item', 'blocks', 'secret', 'list<text>', 'list<number>', 'list<record>']

/** Variables and functions: the parts of a graph that are not cards. */
export function Structure({
  graph,
  current,
  onOpen,
  onChange,
}: {
  graph: Graph
  current: string
  onOpen: (fn: string) => void
  onChange: (g: Graph) => void
}) {
  const ts = t.server.studio
  const [name, setName] = useState('')
  const [fn, setFn] = useState('')
  const valid = (s: string) => /^[a-z][a-z0-9_]{0,31}$/.test(s)
  const vars = graph.variables ?? []
  const setVar = (i: number, v: Partial<Variable>) => onChange({ ...graph, variables: vars.map((x, j) => (j === i ? { ...x, ...v } : x)) })
  return (
    <div className={styles.structure}>
      <section aria-label={ts.structure.functions}>
        <h3 className={styles.family}>{ts.structure.functions}</h3>
        <ul>
          <li>
            <button type="button" className={styles.cardButton} aria-current={current === '' || undefined} onClick={() => onOpen('')}>
              {ts.structure.main}
            </button>
          </li>
          {(graph.functions ?? []).map((f) => (
            <li key={f.name}>
              <button type="button" className={styles.cardButton} aria-current={current === f.name || undefined} onClick={() => onOpen(f.name)}>
                {f.name}
              </button>
            </li>
          ))}
        </ul>
        <form
          className={styles.inline}
          onSubmit={(e) => {
            e.preventDefault()
            if (!valid(fn) || graph.functions?.some((f) => f.name === fn)) return
            onChange({
              ...graph,
              // i18n-ignore: a card kind
              functions: [...(graph.functions ?? []), { name: fn, inputs: [], outputs: [], nodes: [{ id: 'entry', card: 'function.entry', at: [0, 0] }], links: [] }],
            })
            setFn('')
            onOpen(fn)
          }}
        >
          <input value={fn} onChange={(e) => setFn(e.target.value)} placeholder={ts.structure.newFunction} aria-label={ts.structure.newFunction} />
          <button type="submit" className={styles.linkButton} disabled={!valid(fn)}>
            {ts.structure.add}
          </button>
        </form>
      </section>
      {current && <Params key={current} graph={graph} fn={current} onChange={onChange} />}
      <section aria-label={ts.structure.variables}>
        <h3 className={styles.family}>{ts.structure.variables}</h3>
        {vars.map((v, i) => (
          <div key={v.name} className={styles.varRow}>
            <code>{v.name}</code>
            <TypeSelect value={v.type} onChange={(x) => setVar(i, { type: x })} label={ts.structure.type(v.name)} />
            <select value={v.scope} onChange={(e) => setVar(i, { scope: e.target.value as Variable['scope'] })} aria-label={ts.structure.scope(v.name)}>
              <option value="run">{ts.structure.scopes.run}</option>
              <option value="session">{ts.structure.scopes.session}</option>
              <option value="subject">{ts.structure.scopes.subject}</option>
              <option value="module">{ts.structure.scopes.module}</option>
            </select>
            <button
              type="button"
              className={styles.varRemove}
              aria-label={ts.structure.removeVar(v.name)}
              title={ts.structure.removeVar(v.name)}
              onClick={() => onChange({ ...graph, variables: vars.filter((_, j) => j !== i) })}
            >
              <X size={14} aria-hidden="true" />
            </button>
          </div>
        ))}
        <form
          className={styles.inline}
          onSubmit={(e) => {
            e.preventDefault()
            if (!valid(name) || vars.some((v) => v.name === name)) return
            onChange({ ...graph, variables: [...vars, { name, type: 'text', scope: 'run' }] })
            setName('')
          }}
        >
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder={ts.structure.newVariable} aria-label={ts.structure.newVariable} />
          <button type="submit" className={styles.linkButton} disabled={!valid(name)}>
            {ts.structure.add}
          </button>
        </form>
      </section>
    </div>
  )
}

/** A type in words, with what it holds on hover. */
function TypeSelect({ value, onChange, label, choices = types }: { value: string; onChange: (v: string) => void; label: string; choices?: string[] }) {
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} aria-label={label} title={typeHelp(value)}>
      {(choices.includes(value) ? choices : [value, ...choices]).map((x) => (
        <option key={x} value={x} title={typeHelp(x)}>
          {typeLabel(x)}
        </option>
      ))}
    </select>
  )
}

/** What a type holds, said once. */
function typeHelp(type: string): string {
  const th = t.server.studio.typeHelp
  const { list, kind } = typeKind(type)
  return list ? `${th.list} ${th[kind] ?? ''}`.trim() : (th[kind] ?? '')
}

/** A function's inputs and outputs: a name and a type each, added and taken away. */
function Params({ graph, fn, onChange }: { graph: Graph; fn: string; onChange: (g: Graph) => void }) {
  const ts = t.server.studio
  const f = graph.functions?.find((x) => x.name === fn)
  if (!f) return null
  const set = (side: 'inputs' | 'outputs', ps: { name: string; type: string }[]) =>
    onChange({ ...graph, functions: graph.functions!.map((x) => (x.name === fn ? { ...x, [side]: ps } : x)) })
  const side = (which: 'inputs' | 'outputs') => {
    const ps = f[which] ?? []
    const free = (base: string) => {
      let n = base
      for (let i = 2; ps.some((p) => p.name === n); i++) n = `${base}_${i}`
      return n
    }
    return (
      <div className={styles.paramSide}>
        <h4>{which === 'inputs' ? ts.structure.inputs : ts.structure.outputs}</h4>
        {ps.map((pm, i) => (
          <div key={i} className={styles.paramRow}>
            <input
              value={pm.name}
              onChange={(e) => set(which, ps.map((x, j) => (j === i ? { ...x, name: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '_') } : x)))}
              aria-label={ts.structure.paramName}
              spellCheck={false}
            />
            <TypeSelect value={pm.type} onChange={(v) => set(which, ps.map((x, j) => (j === i ? { ...x, type: v } : x)))} label={ts.structure.type(pm.name)} />
            <button type="button" className={styles.varRemove} onClick={() => set(which, ps.filter((_, j) => j !== i))} aria-label={ts.structure.removeParam(pm.name)} title={ts.structure.removeParam(pm.name)}>
              <X size={14} aria-hidden="true" />
            </button>
          </div>
        ))}
        <button type="button" className={styles.linkButton} onClick={() => set(which, [...ps, { name: free(which === 'inputs' ? 'entree' : 'sortie'), type: 'text' }])}>
          {which === 'inputs' ? ts.structure.addInput : ts.structure.addOutput}
        </button>
      </div>
    )
  }
  return (
    <section aria-label={ts.structure.params(fn)}>
      <h3 className={styles.family}>{ts.structure.params(fn)}</h3>
      {side('inputs')}
      {side('outputs')}
    </section>
  )
}
