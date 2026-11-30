import type { Manifest } from '../api'
import type { Graph, Screen, Widget, WidgetSpec } from '../model'

/*
 * The screens of a module (ADR 0037) as the designer edits them: a tree of widgets
 * per surface. Each change gives a new tree; the history and the save are the
 * editor's, as for the graph.
 */

export const ROOT = '' // the screen itself, as a parent

/** The kinds that may stand at the top of a screen, or in a section. */
export const blockKinds = (specs: WidgetSpec[]) => specs.filter((s) => s.root).map((s) => s.kind)

/** Where a widget stands: its parent ('' for the screen) and its place there. */
export type Place = { parent: string; index: number }

export function find(ws: Widget[], id: string): Widget | undefined {
  for (const w of ws) {
    if (w.id === id) return w
    const inner = find(w.children ?? [], id)
    if (inner) return inner
  }
  return undefined
}

/** The parent of a widget ('' for the screen), and its place. */
export function placeOf(ws: Widget[], id: string, parent = ROOT): Place | undefined {
  for (let i = 0; i < ws.length; i++) {
    if (ws[i].id === id) return { parent, index: i }
    const inner = placeOf(ws[i].children ?? [], id, ws[i].id)
    if (inner) return inner
  }
  return undefined
}

/** The kinds a parent accepts. */
export function accepts(specs: WidgetSpec[], ws: Widget[], parent: string): string[] {
  if (parent === ROOT) return blockKinds(specs)
  const p = find(ws, parent)
  return specs.find((s) => s.kind === p?.kind)?.children ?? []
}

const mapChildren = (ws: Widget[], parent: string, change: (children: Widget[]) => Widget[]): Widget[] =>
  parent === ROOT
    ? change(ws)
    : ws.map((w) => (w.id === parent ? { ...w, children: change(w.children ?? []) } : { ...w, children: w.children && mapChildren(w.children, parent, change) }))

export function insert(ws: Widget[], w: Widget, at: Place): Widget[] {
  return mapChildren(ws, at.parent, (c) => [...c.slice(0, at.index), w, ...c.slice(at.index)])
}

export function remove(ws: Widget[], id: string): Widget[] {
  return ws.filter((w) => w.id !== id).map((w) => (w.children ? { ...w, children: remove(w.children, id) } : w))
}

export function update(ws: Widget[], id: string, change: (w: Widget) => Widget): Widget[] {
  return ws.map((w) => (w.id === id ? change(w) : w.children ? { ...w, children: update(w.children, id, change) } : w))
}

/** Moves a widget to a place; nothing if it would go into itself. */
export function move(ws: Widget[], id: string, to: Place): Widget[] {
  const w = find(ws, id)
  const from = placeOf(ws, id)
  if (!w || !from || to.parent === id || (to.parent !== ROOT && find(w.children ?? [], to.parent))) return ws
  // Taking it out shifts the places after it in the same parent.
  const index = from.parent === to.parent && from.index < to.index ? to.index - 1 : to.index
  return insert(remove(ws, id), w, { parent: to.parent, index })
}

/** Every id in the tree. */
export function ids(ws: Widget[], out = new Set<string>()): Set<string> {
  for (const w of ws) {
    out.add(w.id)
    ids(w.children ?? [], out)
  }
  return out
}

/** A new id for a kind: "card_2". */
export function newWidgetId(ws: Widget[], kind: string): string {
  const taken = ids(ws)
  for (let i = 1; ; i++) {
    const id = `${kind}_${i}`
    if (!taken.has(id)) return id
  }
}

/** A copy with new ids, for duplicating. */
export function cloneWidget(ws: Widget[], w: Widget): Widget {
  const taken = ids(ws)
  const fresh = (kind: string) => {
    for (let i = 1; ; i++) {
      const id = `${kind}_${i}`
      if (!taken.has(id)) {
        taken.add(id)
        return id
      }
    }
  }
  const copy = (x: Widget): Widget => ({ ...x, id: fresh(x.kind), children: x.children?.map(copy) })
  return copy(w)
}

/**
 * A new widget, ready to be seen: its required properties written, and one
 * child where a container needs one (a row of cards has a card).
 */
export function makeWidget(specs: WidgetSpec[], kind: string, ws: Widget[], locale: string, surface: string): Widget {
  const spec = specs.find((s) => s.kind === kind)!
  const taken = ids(ws)
  const fresh = (k: string) => {
    for (let i = 1; ; i++) {
      const id = `${k}_${i}`
      if (!taken.has(id)) {
        taken.add(id)
        return id
      }
    }
  }
  const lang = locale.startsWith('fr') ? 'fr' : 'en'
  const build = (k: string): Widget => {
    const s = specs.find((x) => x.kind === k)!
    const props: Record<string, unknown> = {}
    for (const p of s.props) {
      if (!p.required) continue
      if (p.kind === 'text') props[p.name] = p.label[lang] ?? p.label.fr ?? p.name
      else if (p.kind === 'enum') props[p.name] = p.enum?.[0]
      else if (p.kind === 'name') props[p.name] = `${k}_${taken.size}`.replace(/[^a-z0-9_]/g, '_')
      else if (p.kind === 'action') props[p.name] = p.name === 'submit_action' ? { invoke: 'envoyer' } : { open_surface: surface }
      else if (p.kind === 'number') props[p.name] = 0
      else if (p.kind === 'bool') props[p.name] = false
    }
    const w: Widget = { id: fresh(k), kind: k, props }
    const first = s.children?.[0]
    if (first && k !== 'section' && k !== 'field') w.children = [build(first)]
    return w
  }
  void spec
  return build(kind)
}

/** The screens of a graph, and its format: 2 as soon as one is drawn. */
export function withScreens(g: Graph, screens: Record<string, Screen>): Graph {
  const drawn = Object.keys(screens).length > 0
  // Points on a wire are of format 2 too: an engine of format 1 would refuse them.
  const via = [g.links, ...(g.functions ?? []).map((f) => f.links)].some((ls) => ls.some((l) => l.via?.length))
  const next: Graph = { ...g, screens: drawn ? screens : undefined, format: drawn || via ? 2 : 1 }
  if (!drawn) delete next.screens
  return next
}

/** The manifest asks an engine of the graph's format. */
export function withEngineFormat(m: Manifest, g: Graph): Manifest {
  const engine = (m.engine ?? {}) as { id?: string; format?: number }
  if (engine.format === g.format) return m
  return { ...m, engine: { ...engine, format: g.format } }
}

/** A property bound to a value: its path, or null when it is written. */
export const bindOf = (v: unknown): string | null =>
  v && typeof v === 'object' && typeof (v as { bind?: unknown }).bind === 'string' ? (v as { bind: string }).bind : null

/** The cards that bind the screens to the logic. */
export const KINDS = {
  render: 'event.surface_render', // i18n-ignore: a card's kind
  action: 'event.surface_action', // i18n-ignore: a card's kind
  give: 'return.screen', // i18n-ignore: a card's kind
  refresh: 'return.refresh', // i18n-ignore: a card's kind
} as const
