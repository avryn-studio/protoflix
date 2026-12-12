/*
 * The editor's model of a described module (ADR 0038): graph.json as the server
 * reads it, and the edits the canvas makes. The server stays the judge: it checks
 * each version (/admin/blueprints/check) and gives every card's pins. Here, only
 * what a click needs at once: may this output go into that input?
 */

export type Literal = unknown

export type GraphNode = {
  id: string
  card: string
  config?: Record<string, unknown>
  values?: Record<string, Literal>
  at?: [number, number]
  comment?: string
}

/** A link, and the points it passes through on the canvas (format 2; the engine ignores them). */
export type GraphLink = { from: string; to: string; via?: [number, number][] }

export type Param = { name: string; type: string }

/** A frame with a title around cards, for the reader; the engine ignores it. */
export type GraphComment = { text: string; at: [number, number]; size?: [number, number] }

export type GraphFunction = { name: string; inputs?: Param[]; outputs?: Param[]; nodes: GraphNode[]; links: GraphLink[]; comments?: GraphComment[] }

export type Variable = { name: string; type: string; scope: 'run' | 'session' | 'subject' | 'module'; default?: Literal }

export type Graph = {
  /** 1, or 2 once a screen is drawn (ADR 0037). */
  format: number
  variables?: Variable[]
  functions?: GraphFunction[]
  nodes: GraphNode[]
  links: GraphLink[]
  comments?: GraphComment[]
  /** The layouts of the surfaces, by surface name (format 2). */
  screens?: Record<string, Screen>
}

/** A widget of a screen: a block of ADR 0030, or an element of one. */
export type Widget = {
  id: string
  kind: string
  /** Each written (a text, {fr, en}, a number…) or bound ({bind: "name"}); images and actions have their own shape. */
  props?: Record<string, unknown>
  children?: Widget[]
  repeat?: { over: string; as: string }
  /** Shown only when this value is set (yes, a text or a list not empty, a number not zero), or not set with `not`. */
  visible?: { bind: string; not?: boolean }
}

/** The layout of a surface, and the values the logic gives it. */
export type Screen = { values?: Param[]; title?: unknown; blocks: Widget[] }

/** A kind of widget, as the server describes it (GET /admin/blueprints/cards). */
export type WidgetSpec = {
  kind: string
  label: Record<string, string>
  help?: Record<string, string>
  root?: boolean
  children?: string[]
  props: { name: string; kind: string; required?: boolean; enum?: string[]; label: Record<string, string> }[]
  card: string
}

export type Pin = { name: string; type: string; optional?: boolean }

export type ConfigField = { name: string; kind: string; required?: boolean; enum?: string[]; min?: number; max?: number }

export type Card = {
  kind: string
  family: string
  label: Record<string, string>
  help?: Record<string, string>
  pure?: boolean
  event?: boolean
  config?: ConfigField[]
  inputs?: Pin[]
  outputs?: Pin[]
  exec_outputs?: string[]
  dynamic?: boolean
  only?: 'main' | 'function'
}

export type NodeInfo = { inputs: Pin[]; outputs: Pin[]; exec_outputs: string[]; exec: boolean; error?: BlueprintError }

export type BlueprintError = { code: string; message: string; function?: string; node?: string; screen?: string; widget?: string }

export const emptyGraph = (): Graph => ({ format: 1, variables: [], functions: [], nodes: [], links: [] })

/** The pins of a card before the server has answered: its static ones. */
export function staticInfo(card: Card | undefined): NodeInfo {
  return {
    inputs: card?.inputs ?? [],
    outputs: card?.outputs ?? [],
    exec_outputs: card?.exec_outputs ?? [],
    exec: !!card && !card.pure && !card.event,
  }
}

const listOf = (t: string) => (t.startsWith('list<') && t.endsWith('>') ? t.slice(5, -1) : '')

/** Whether a value of type from may go into a pin of type to: the server's rule
 * (internal/blueprint, Assignable), with T still unknown here. */
export function assignable(from: string, to: string): boolean {
  if (from === 'exec' || to === 'exec') return from === to
  if (from === to) return true
  if (from === 'secret') return false
  if (to === 'any' || to === 'T') return true
  if (from === 'T') return to !== 'secret'
  if (to === 'secret') return from === 'text'
  const fe = listOf(from)
  const te = listOf(to)
  if (fe && te) return te === 'any' || te === 'T' || fe === 'T' || assignable(fe, te)
  return false
}

/** Where the cards being edited are: the main graph, or a function. */
export type Scope = { nodes: GraphNode[]; links: GraphLink[]; comments?: GraphComment[] }

export function scopeOf(g: Graph, fn: string): Scope {
  if (!fn) return g
  return g.functions?.find((f) => f.name === fn) ?? { nodes: [], links: [] }
}

/** withScope returns a graph whose scope fn is changed by edit. */
export function withScope(g: Graph, fn: string, edit: (s: Scope) => Scope): Graph {
  if (!fn) {
    const s = edit({ nodes: g.nodes, links: g.links, comments: g.comments })
    const out = { ...g, nodes: s.nodes, links: s.links, comments: s.comments?.length ? s.comments : undefined }
    if (!out.comments) delete out.comments
    return out
  }
  return {
    ...g,
    functions: (g.functions ?? []).map((f) => {
      if (f.name !== fn) return f
      const s = edit({ nodes: f.nodes, links: f.links, comments: f.comments })
      const out = { ...f, nodes: s.nodes, links: s.links, comments: s.comments?.length ? s.comments : undefined }
      if (!out.comments) delete out.comments
      return out
    }),
  }
}

/** A new id for a card of this kind, unique in the scope: "http_request_2". */
export function newId(s: Scope, kind: string): string {
  const base = kind.split('.').pop()!.replace(/[^a-z0-9_]/g, '_').slice(0, 40) || 'card'
  const taken = new Set(s.nodes.map((n) => n.id))
  for (let i = 1; ; i++) {
    const id = i === 1 ? base : `${base}_${i}`
    if (!taken.has(id)) return id
  }
}

export const pinOf = (ref: string) => {
  const i = ref.indexOf('.')
  return { node: ref.slice(0, i), pin: ref.slice(i + 1) }
}

export function addNode(s: Scope, card: Card, at: [number, number]): { scope: Scope; id: string } {
  const id = newId(s, card.kind)
  const node: GraphNode = { id, card: card.kind, at }
  // A required setting with a list of choices starts on the first.
  for (const f of card.config ?? []) {
    if (f.required && f.kind === 'enum' && f.enum?.length) node.config = { ...node.config, [f.name]: f.enum[0] }
    if (f.required && f.kind === 'int') node.config = { ...node.config, [f.name]: f.min ?? 1 }
  }
  return { scope: { ...s, nodes: [...s.nodes, node] }, id }
}

/** Copies of several cards beside them, with the links between them (not those to others). */
export function duplicateMany(s: Scope, ids: string[]): Scope {
  const chosen = new Set(ids)
  const rename: Record<string, string> = {}
  let next: Scope = s
  for (const n of s.nodes) {
    if (!chosen.has(n.id)) continue
    const id = newId(next, n.card)
    rename[n.id] = id
    next = { ...next, nodes: [...next.nodes, { ...n, id, at: [(n.at?.[0] ?? 0) + 48, (n.at?.[1] ?? 0) + 48] }] }
  }
  const inside = s.links.filter((l) => chosen.has(pinOf(l.from).node) && chosen.has(pinOf(l.to).node))
  const copied = inside.map((l) => {
    const a = pinOf(l.from)
    const b = pinOf(l.to)
    return { from: `${rename[a.node]}.${a.pin}`, to: `${rename[b.node]}.${b.pin}` }
  })
  return { ...next, links: [...next.links, ...copied] }
}

export function removeNodes(s: Scope, ids: Set<string>): Scope {
  return {
    ...s,
    nodes: s.nodes.filter((n) => !ids.has(n.id)),
    links: s.links.filter((l) => !ids.has(pinOf(l.from).node) && !ids.has(pinOf(l.to).node)),
  }
}

export function moveNode(s: Scope, id: string, at: [number, number]): Scope {
  return { ...s, nodes: s.nodes.map((n) => (n.id === id ? { ...n, at } : n)) }
}

export function updateNode(s: Scope, id: string, change: (n: GraphNode) => GraphNode): Scope {
  return { ...s, nodes: s.nodes.map((n) => (n.id === id ? change(n) : n)) }
}

/** Links an output to an input. An input takes one link and an execution output
 * leads to one card: an older link there is replaced, and the value is dropped. */
export function connect(s: Scope, from: string, to: string, execOut: boolean): Scope {
  const target = pinOf(to)
  const links = s.links.filter((l) => l.to !== to || execOut).filter((l) => !(execOut && l.from === from))
  const nodes = execOut
    ? s.nodes
    : s.nodes.map((n) => {
        if (n.id !== target.node || !n.values || !(target.pin in n.values)) return n
        const values = { ...n.values }
        delete values[target.pin]
        return { ...n, values: Object.keys(values).length ? values : undefined }
      })
  return { ...s, nodes, links: [...links, { from, to }] }
}

export function disconnect(s: Scope, link: GraphLink): Scope {
  return { ...s, links: s.links.filter((l) => !(l.from === link.from && l.to === link.to)) }
}

/** History of edits, for undo and redo. */
export type History<T> = { past: T[]; present: T; future: T[] }

export const history = <T>(present: T): History<T> => ({ past: [], present, future: [] })

export function push<T>(h: History<T>, next: T): History<T> {
  if (next === h.present) return h
  return { past: [...h.past.slice(-99), h.present], present: next, future: [] }
}

export function undo<T>(h: History<T>): History<T> {
  if (!h.past.length) return h
  return { past: h.past.slice(0, -1), present: h.past[h.past.length - 1], future: [h.present, ...h.future] }
}

export function redo<T>(h: History<T>): History<T> {
  if (!h.future.length) return h
  return { past: [...h.past, h.present], present: h.future[0], future: h.future.slice(1) }
}

/** The text of a card in the person's language. */
export const label = (texts: Record<string, string> | undefined, locale: string) =>
  texts?.[locale.slice(0, 2)] ?? texts?.en ?? texts?.fr ?? ''

/** Cards the palette shows, by search: label, kind or help. */
export function search(cards: Card[], query: string, locale: string, docs?: Record<string, { what: string; when: string; how?: string[] }> | null): Card[] {
  const q = plain(query.trim())
  if (!q) return cards
  const score = (c: Card) => {
    const name = plain(label(c.label, locale))
    if (name.startsWith(q)) return 0
    if (name.split(/\s+/).some((w) => w.startsWith(q))) return 1
    if (name.includes(q)) return 2
    const d = docs?.[c.kind]
    if (d && plain(`${d.what} ${d.when}`).includes(q)) return 3
    if (plain(`${c.kind} ${label(c.help, locale)} ${d?.how?.join(' ') ?? ''}`).includes(q)) return 4
    return 9
  }
  return cards
    .map((c) => ({ c, s: score(c) }))
    .filter((x) => x.s < 9)
    .sort((a, b) => a.s - b.s)
    .map((x) => x.c)
}

/** A text without its accents nor its capitals, to compare. */
const plain = (s: string) =>
  s
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()

/** A file's name as the module may use it: lower case, no spaces. */
export function assetNameOf(file: string): string {
  const dot = file.lastIndexOf('.')
  const ext = (dot >= 0 ? file.slice(dot + 1) : '').toLowerCase().replace('jpeg', 'jpg')
  const base = (dot >= 0 ? file.slice(0, dot) : file)
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/^[-_]+|[-_]+$/g, '')
    .slice(0, 60)
  return `${base || 'image'}.${ext}`
}
