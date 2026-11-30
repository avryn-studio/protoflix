import type { Graph, GraphLink, GraphNode, Param, Screen, Widget, WidgetSpec } from '../model'
import { pinOf, removeNodes } from '../model'
import { KINDS } from './tree'

/*
 * A screen made in the logic, taken over by the designer (ADR 0037): its block
 * cards become widgets, and what the logic computed for them becomes the
 * screen's values, given by « Donner les valeurs de l'écran » in place of
 * « Rendre une page ». Nothing the screen showed is lost:
 * - a written text stays written;
 * - a computed one becomes a value of the screen, linked from where it came;
 * - a list made in a loop becomes a value repeated by one widget, whose
 *   properties read each element (the records the cards made: title, detail…);
 * - a list written card by card (« Faire une liste ») becomes as many widgets.
 * The other endings of the same event (an empty state, a warning) stay as they
 * are: « Rendre une page » still works beside a drawn screen.
 */

type TypeOf = (node: string, pin: string) => string | undefined

export type TakeOver = { graph: Graph; widgets: number; values: number; dropped: number }

const isExec = (l: GraphLink) => pinOf(l.to).pin === 'exec'

// The input of each container that holds its elements, and the kind of these elements.
// i18n-ignore: card pins and widget kinds
const ELEMENTS: Record<string, { pin: string; kind: string }> = {
  list: { pin: 'rows', kind: 'row' },
  cards: { pin: 'cards', kind: 'card' },
  stats: { pin: 'stats', kind: 'stat' },
  actions: { pin: 'buttons', kind: 'button' },
  form: { pin: 'fields', kind: 'field' },
  field: { pin: 'choices', kind: 'choice' },
}

/** The name of a screen value: lower case, free in the screen. */
function nameFor(wish: string, taken: Set<string>): string {
  const base =
    wish
      .toLowerCase()
      .replace(/[^a-z0-9_]+/g, '_')
      .replace(/^[^a-z]+/, '')
      .slice(0, 28) || 'valeur'
  let out = base
  for (let i = 2; taken.has(out); i++) out = `${base}_${i}`
  taken.add(out)
  return out
}

export function takeOver(graph: Graph, surface: string, specs: WidgetSpec[], typeOf: TypeOf): TakeOver | { why: 'no_logic' | 'no_page' } {
  const nodes = new Map(graph.nodes.map((n) => [n.id, n]))
  const ev = graph.nodes.find((n) => n.card === KINDS.render && n.config?.surface === surface)
  if (!ev) return { why: 'no_logic' }

  // The cards the event runs, in order, and the pages it may give.
  const next = (id: string) => graph.links.filter((l) => isExec(l) && pinOf(l.from).node === id).map((l) => pinOf(l.to).node)
  const reached: string[] = []
  const queue = [ev.id]
  while (queue.length) {
    const id = queue.shift()!
    if (reached.includes(id)) continue
    reached.push(id)
    queue.push(...next(id))
  }
  const into = (node: string, pin: string) => {
    const l = graph.links.find((x) => !isExec(x) && x.to === `${node}.${pin}`)
    return l ? pinOf(l.from) : null
  }
  // The screen is the page that shows the most, data first: a warning or an empty
  // state is another ending of the same screen (the feed down, nothing to show).
  const pages = reached.map((id) => nodes.get(id)!).filter((n) => n.card === 'return.page') // i18n-ignore: a card kind
  const weigh = (node: string, pin: string, seen = new Set<string>()): number => {
    const src = into(node, pin)
    if (!src || seen.has(src.node)) return 0
    seen.add(src.node)
    const n = nodes.get(src.node)!
    // Data from the logic weighs more than a block.
    if (!n.card.startsWith('ui.')) return 2
    const pins = graph.links.filter((l) => pinOf(l.to).node === n.id).map((l) => pinOf(l.to).pin)
    // i18n-ignore: card kinds
    const ending = n.card === 'ui.notice' || n.card === 'ui.empty' ? -1 : 0
    return 1 + ending + pins.reduce((s, p) => s + weigh(n.id, p, seen), 0)
  }
  const page = pages.sort((a, b) => weigh(b.id, 'blocks') + weigh(b.id, 'title') - (weigh(a.id, 'blocks') + weigh(a.id, 'title')))[0]
  if (!page) return { why: 'no_page' }

  const spec = (kind: string) => specs.find((s) => s.kind === kind)
  const values: Param[] = []
  const valueNames = new Set<string>()
  // Each value of the screen, and the output the logic gives it from.
  const feeds: { value: string; from: string; page: string }[] = []
  // The page being turned into widgets: the values it reads are given by its own ending.
  let current = ''
  const used = new Set<string>() // the block cards turned into widgets
  let count = 0
  let dropped = 0
  const widgetIds = new Set<string>()
  const wid = (kind: string) => {
    for (let i = 1; ; i++) {
      const id = `${kind}_${i}`
      if (!widgetIds.has(id)) {
        widgetIds.add(id)
        return id
      }
    }
  }

  /** A value of the screen given from an output of the logic (once per output). */
  const valueFrom = (src: { node: string; pin: string }, wish: string, fallback: string): string => {
    const from = `${src.node}.${src.pin}`
    const known = feeds.find((f) => f.from === from)
    if (known) return known.value
    const name = nameFor(wish, valueNames)
    values.push({ name, type: typeOf(src.node, src.pin) ?? fallback })
    feeds.push({ value: name, from, page: current })
    return name
  }

  /** An image or an action, when a card writes it whole; undefined when it depends on the run. */
  const shaped = (src: { node: string; pin: string }): unknown => {
    const n = nodes.get(src.node)
    const c = n?.config ?? {}
    const params = n && into(n.id, 'params')
    if (!n || params) return undefined
    let out: unknown
    switch (n.card) {
      // i18n-ignore: a card kind
      case 'ui.image_asset':
        out = { asset: c.name }
        break
      // i18n-ignore: a card kind
      case 'ui.action_open_surface':
        out = { open_surface: c.surface }
        break
      // i18n-ignore: a card kind
      case 'ui.action_invoke': {
        const confirm = n.values?.confirm
        out = { invoke: c.action, ...(c.destructive ? { destructive: true } : {}), ...(confirm !== undefined && !into(n.id, 'confirm') ? { confirm } : {}) }
      }
    }
    if (out !== undefined) used.add(n.id)
    return out
  }

  /**
   * The properties of a widget from its block card. `el` is the name of the
   * repeated element when the card is a template: what it computed is read from
   * the element (the records keep the properties' names).
   */
  const propsOf = (n: GraphNode, kind: string, el?: string): Record<string, unknown> => {
    const out: Record<string, unknown> = {}
    for (const p of spec(kind)?.props ?? []) {
      const literal = n.values?.[p.name] ?? n.config?.[p.name]
      const src = into(n.id, p.name)
      if (!src) {
        if (literal !== undefined) out[p.name] = literal
        continue
      }
      if (p.kind === 'image' || p.kind === 'action') {
        const v = shaped(src)
        if (v !== undefined) out[p.name] = v
        else dropped++
        continue
      }
      if (p.kind === 'enum' || p.kind === 'name') {
        dropped++
        continue
      }
      out[p.name] = { bind: el ? `${el}.${p.name}` : valueFrom(src, `${kind}_${p.name}`, p.kind === 'number' ? 'number' : 'text') }
    }
    return out
  }

  /** A block card and what it holds, as a widget. */
  const widgetOf = (n: GraphNode, el?: string): Widget | null => {
    const kind = n.card.slice('ui.'.length)
    if (!spec(kind)) return null
    used.add(n.id)
    count++
    const w: Widget = { id: wid(kind), kind, props: propsOf(n, kind, el) }
    if (kind === 'section') w.children = blocksFrom(n.id, 'blocks')
    const holds = ELEMENTS[kind]
    if (holds) w.children = elementsFrom(n.id, holds.pin, holds.kind)
    if (w.props && !Object.keys(w.props).length) delete w.props
    return w
  }

  /** The blocks that reach an input: through « Assembler des blocs », section by section. */
  const blocksFrom = (node: string, pin: string): Widget[] => {
    const src = into(node, pin)
    if (!src) return []
    const n = nodes.get(src.node)!
    // i18n-ignore: a card kind
    if (n.card === 'ui.join') {
      used.add(n.id)
      const out: Widget[] = []
      for (let i = 1; i <= Number(n.config?.count ?? 0); i++) out.push(...blocksFrom(n.id, `blocks_${i}`))
      return out
    }
    // « Choisir une valeur » between two blocks: both, each shown when its side is met.
    // i18n-ignore: a card kind
    const cond = n.card === 'value.select' ? into(n.id, 'condition') : null
    if (cond) {
      used.add(n.id)
      const name = valueFrom(cond, 'condition', 'bool')
      const yes = blocksFrom(n.id, 'if_true').map((x) => ({ ...x, visible: { bind: name } }))
      const no = blocksFrom(n.id, 'if_false').map((x) => ({ ...x, visible: { bind: name, not: true } }))
      return [...yes, ...no]
    }
    const w = n.card.startsWith('ui.') ? widgetOf(n) : null
    if (!w) dropped++
    return w ? [w] : []
  }

  /** The elements of a container: written one by one, or one repeated on a list the logic makes. */
  const elementsFrom = (node: string, pin: string, kind: string): Widget[] => {
    const src = into(node, pin)
    if (!src) return []
    const n = nodes.get(src.node)!
    // « Faire une liste » of block cards: as many widgets.
    // i18n-ignore: a card kind
    if (n.card === 'list.make') {
      used.add(n.id)
      const out: Widget[] = []
      for (let i = 1; i <= Number(n.config?.count ?? 0); i++) {
        const item = into(n.id, `item_${i}`)
        const card = item && nodes.get(item.node)
        if (card?.card === `ui.${kind}`) {
          const w = widgetOf(card)
          if (w) out.push(w)
        } else dropped++
      }
      return out
    }
    // A list made otherwise (a loop, a variable): one widget repeated on it, from the card that makes its elements.
    const template = graph.nodes.find((x) => x.card === `ui.${kind}` && !used.has(x.id) && reachedFrom(x.id))
    // i18n-ignore: a card kind
    const list = valueFrom(src, n.card === 'var.get' ? String(n.config?.name ?? kind) : `${kind}s`, 'list<record>')
    const el = nameFor(kind === 'row' ? 'ligne' : kind === 'card' ? 'carte' : kind, new Set(valueNames))
    const w: Widget = template ? widgetOf(template, el)! : { id: wid(kind), kind, props: {} }
    if (!template) count++
    // The template keeps feeding the list: it stays in the logic.
    if (template) used.delete(template.id)
    w.repeat = { over: list, as: el }
    return [w]
  }

  // A card feeds the run of this event: it, or a card after it, is reached.
  const reachedFrom = (id: string, seen = new Set<string>()): boolean => {
    if (reached.includes(id)) return true
    if (seen.has(id)) return false
    seen.add(id)
    return graph.links.filter((l) => pinOf(l.from).node === id).some((l) => reachedFrom(pinOf(l.to).node, seen))
  }

  // The title first: it is the first value a reader meets.
  current = page.id
  const title = into(page.id, 'title')
  const titleValue = title ? { bind: valueFrom(title, 'titre', 'text') } : page.values?.title
  let blocks = blocksFrom(page.id, 'blocks')

  // The other endings (a warning, an empty state) become blocks of the same screen,
  // each shown when its ending gives its mark; the main blocks hide then.
  const others = pages.filter((x) => x.id !== page.id)
  const marks: { page: GraphNode; mark: string }[] = []
  let other = ''
  if (others.length) {
    other = nameFor('autre_fin', valueNames)
    values.push({ name: other, type: 'bool' })
    const shown: Widget[] = []
    for (const o of others) {
      current = o.id
      const ws = blocksFrom(o.id, 'blocks')
      const first = ws[0]?.kind
      const mark = nameFor(first === 'notice' ? 'probleme' : first === 'empty' ? 'vide' : 'fin', valueNames)
      values.push({ name: mark, type: 'bool' })
      marks.push({ page: o, mark })
      shown.push(...ws.map((w) => ({ ...w, visible: { bind: mark } })))
    }
    count++
    blocks = [...shown, { id: wid('section'), kind: 'section', visible: { bind: other, not: true }, children: blocks }]
  }
  const screen: Screen = { blocks }
  if (titleValue !== undefined) screen.title = titleValue
  if (values.length) screen.values = values

  // The logic: « Donner les valeurs de l'écran » where each page was given, fed from the same outputs.
  const taken = new Set(graph.nodes.map((n) => n.id))
  const fresh = (base: string) => {
    let out = base
    for (let i = 2; taken.has(out); i++) out = `${base}_${i}`
    taken.add(out)
    return out
  }
  const endings = [{ page, mark: '' }, ...marks]
  const rets = endings.map(({ page: pg, mark }) => ({
    pg,
    node: {
      id: fresh('screen_values'),
      card: KINDS.give,
      config: { surface },
      at: pg.at,
      ...(mark ? { values: { [mark]: true, [other]: true } } : {}),
    } as GraphNode,
  }))
  const replaced = new Set(endings.map((e) => e.page.id))
  let links = graph.links.filter((l) => !replaced.has(pinOf(l.to).node))
  for (const { pg, node } of rets) {
    links = links
      .concat(graph.links.filter((l) => isExec(l) && pinOf(l.to).node === pg.id).map((l) => ({ from: l.from, to: `${node.id}.exec` })))
      .concat(feeds.filter((f) => f.page === pg.id).map((f) => ({ from: f.from, to: `${node.id}.${f.value}` })))
  }
  let scope = { nodes: [...graph.nodes, ...rets.map((r) => r.node)], links }
  // The block cards the pages alone used go with them.
  const gone = new Set<string>(replaced)
  for (let changed = true; changed; ) {
    changed = false
    for (const id of used) {
      if (gone.has(id)) continue
      const out = scope.links.filter((l) => pinOf(l.from).node === id)
      if (out.every((l) => gone.has(pinOf(l.to).node))) {
        gone.add(id)
        changed = true
      }
    }
  }
  scope = removeNodes(scope, gone)
  links = scope.links
  return {
    graph: { ...graph, nodes: scope.nodes, links, screens: { ...graph.screens, [surface]: screen } },
    widgets: count,
    values: values.length,
    dropped,
  }
}
