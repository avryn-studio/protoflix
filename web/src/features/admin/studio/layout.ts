import { pinOf } from './model'
import type { Card, GraphComment, GraphNode, NodeInfo, Scope } from './model'

/* Where things are on a card, and where the cards go when they are tidied. */

export const ROW = 24
/** The header of a card that runs (an event, an action), and of a pure one. */
export const HEADER = 36
export const HEADER_PURE = 30
const MIN_WIDTH = 188
const MAX_WIDTH = 300

export type Row = { name: string; type: string; optional?: boolean; exec?: boolean }

/** What a card is for, which decides its shape: where a run starts, a step of it, or a value worked out on demand. */
export type Role = 'event' | 'action' | 'pure'

export function roleOf(card: Card | undefined, info: NodeInfo): Role {
  if (card?.event) return 'event'
  return info.exec || (info.exec_outputs ?? []).length ? 'action' : 'pure'
}

/** Rows of a card: the execution pins first, then the data pins. */
export function rows(info: NodeInfo) {
  const ins: Row[] = [...(info.exec ? [{ name: 'exec', type: 'exec', exec: true }] : []), ...(info.inputs ?? [])]
  const outs: Row[] = [...(info.exec_outputs ?? []).map((name) => ({ name, type: 'exec', exec: true })), ...(info.outputs ?? [])]
  return { ins, outs }
}

export type Shape = { role: Role; width: number; header: number; height: number; ins: Row[]; outs: Row[] }

// About the width of a character at the sizes the card uses, to size it before it is drawn.
const TITLE_CH = 7.4
const PIN_CH = 6.2

/** The size of a card: as wide as its title and its pins' names need, within bounds. */
export function shapeOf(info: NodeInfo, card: Card | undefined, title: string, pinLabel: (name: string) => string): Shape {
  const role = roleOf(card, info)
  const { ins, outs } = rows(info)
  const longest = (list: Row[]) => Math.max(0, ...list.filter((r) => !r.exec).map((r) => pinLabel(r.name).length))
  const pins = (longest(ins) + longest(outs)) * PIN_CH + 56
  const head = title.length * TITLE_CH + 64
  const width = Math.round(Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, head, pins)) / 4) * 4
  const header = role === 'pure' ? HEADER_PURE : HEADER
  return { role, width, header, height: header + Math.max(ins.length, outs.length, 1) * ROW + 10, ins, outs }
}

/** The point of a pin, in the canvas's coordinates. */
export function pinPoint(at: [number, number], s: Shape, side: 'in' | 'out', name: string): [number, number] {
  const list = side === 'in' ? s.ins : s.outs
  const i = Math.max(0, list.findIndex((p) => p.name === name))
  return [side === 'in' ? at[0] : at[0] + s.width, at[1] + s.header + i * ROW + ROW / 2]
}

/** A literal as a card shows it. */
export function short(v: unknown): string {
  if (typeof v === 'string') return v.length > 18 ? `${v.slice(0, 17)}…` : v
  if (v && typeof v === 'object' && !Array.isArray(v)) {
    const o = v as Record<string, unknown>
    if (typeof o.fr === 'string') return short(o.fr)
  }
  const s = JSON.stringify(v)
  return s.length > 18 ? `${s.slice(0, 17)}…` : s
}

const GAP_X = 72
const GAP_Y = 36

/**
 * Where each card goes when tidied, left to right in the order things happen:
 * - the events start the columns;
 * - every card goes after all the cards it depends on, so links run left to right;
 * - a value worked out on demand goes just before the first card that reads it.
 * In each column, the cards are ordered after their neighbours' places (the
 * barycentre method), which removes most crossings.
 */
export function arrange(scope: Scope, shapes: Record<string, Shape>): Record<string, [number, number]> {
  const ids = scope.nodes.map((n) => n.id)
  const role = (id: string) => shapes[id]?.role ?? 'pure'
  const execNext: Record<string, string[]> = {}
  const readers: Record<string, string[]> = {}
  const neighbours: Record<string, Set<string>> = {}
  for (const id of ids) {
    execNext[id] = []
    readers[id] = []
    neighbours[id] = new Set()
  }
  for (const l of scope.links) {
    const a = pinOf(l.from).node
    const b = pinOf(l.to).node
    if (!(a in execNext) || !(b in execNext) || a === b) continue
    const exec = shapes[a]?.outs.find((r) => r.name === pinOf(l.from).pin)?.exec
    if (exec) execNext[a].push(b)
    else readers[a].push(b)
    neighbours[a].add(b)
    neighbours[b].add(a)
  }

  // Every link goes left to right: a card stands after all it depends on (longest path).
  const layer: Record<string, number> = Object.fromEntries(ids.map((id) => [id, 0]))
  const edges: [string, string][] = []
  for (const id of ids) {
    for (const n of execNext[id]) edges.push([id, n])
    for (const n of readers[id]) edges.push([id, n])
  }
  for (let round = 0; round < ids.length; round++) {
    let changed = false
    for (const [a, b] of edges) {
      if (layer[b] < layer[a] + 1 && layer[a] + 1 < ids.length) {
        layer[b] = layer[a] + 1
        changed = true
      }
    }
    if (!changed) break
  }
  // A value worked out on demand comes as close as it can to the first card that reads it.
  for (let round = 0; round < ids.length; round++) {
    let changed = false
    for (const id of ids) {
      if (role(id) !== 'pure' || !readers[id].length) continue
      const want = Math.min(...readers[id].map((r) => layer[r])) - 1
      if (want > layer[id]) {
        layer[id] = want
        changed = true
      }
    }
    if (!changed) break
  }
  const low = Math.min(0, ...ids.map((id) => layer[id]))
  const columns: string[][] = []
  for (const id of ids) {
    const c = layer[id] - low
    ;(columns[c] ??= []).push(id)
  }
  const cols = columns.filter(Boolean)

  // Order in each column after the neighbours' rows, sweeping both ways.
  const rank: Record<string, number> = {}
  const original = Object.fromEntries(scope.nodes.map((n) => [n.id, n.at?.[1] ?? 0]))
  for (const col of cols) {
    col.sort((a, b) => original[a] - original[b])
    col.forEach((id, i) => (rank[id] = i))
  }
  const sweep = (order: string[][]) => {
    for (const col of order) {
      const bary = (id: string) => {
        const ns = [...neighbours[id]].map((n) => rank[n])
        return ns.length ? ns.reduce((a, b) => a + b, 0) / ns.length : rank[id]
      }
      col.sort((a, b) => bary(a) - bary(b))
      col.forEach((id, i) => (rank[id] = i))
    }
  }
  for (let i = 0; i < 4; i++) {
    sweep(cols)
    sweep([...cols].reverse())
  }

  const out: Record<string, [number, number]> = {}
  let x = 40
  for (const col of cols) {
    let y = 40
    let wide = 0
    for (const id of col) {
      const s = shapes[id]
      out[id] = [x, y]
      y += (s?.height ?? 120) + GAP_Y
      wide = Math.max(wide, s?.width ?? MIN_WIDTH)
    }
    x += wide + GAP_X
  }
  return out
}

/** The box around the cards, to fit them in view or draw the map. */
export function bounds(nodes: GraphNode[], shapes: Record<string, Shape>, comments: GraphComment[] = []) {
  if (!nodes.length && !comments.length) return null
  let x1 = Infinity
  let y1 = Infinity
  let x2 = -Infinity
  let y2 = -Infinity
  // The comment frames count: their titles stay in view.
  for (const c of comments) {
    const [w, h] = c.size ?? [320, 200]
    x1 = Math.min(x1, c.at[0])
    y1 = Math.min(y1, c.at[1])
    x2 = Math.max(x2, c.at[0] + w)
    y2 = Math.max(y2, c.at[1] + h)
  }
  for (const n of nodes) {
    const [x, y] = n.at ?? [0, 0]
    const s = shapes[n.id]
    x1 = Math.min(x1, x)
    y1 = Math.min(y1, y)
    x2 = Math.max(x2, x + (s?.width ?? MIN_WIDTH))
    y2 = Math.max(y2, y + (s?.height ?? 100))
  }
  return { x: x1, y: y1, w: x2 - x1, h: y2 - y1 }
}

/**
 * Tidying by starting point: each event and what it runs (with the values they
 * read) in a band of its own, one under the other, each in a frame with its
 * name. What no event reaches goes in a last band, without a frame.
 */
export function arrangeByEvent(
  scope: Scope,
  shapes: Record<string, Shape>,
  nameOf: (n: GraphNode) => string,
): { places: Record<string, [number, number]>; frames: GraphComment[] } {
  const ids = new Set(scope.nodes.map((n) => n.id))
  const execNext: Record<string, string[]> = {}
  const feeders: Record<string, string[]> = {}
  for (const id of ids) {
    execNext[id] = []
    feeders[id] = []
  }
  for (const l of scope.links) {
    const a = pinOf(l.from).node
    const b = pinOf(l.to).node
    if (!ids.has(a) || !ids.has(b)) continue
    if (pinOf(l.to).pin === 'exec') execNext[a].push(b)
    else feeders[b].push(a)
  }
  const events = scope.nodes
    .filter((n) => shapes[n.id]?.role === 'event')
    .sort((a, b) => (a.at?.[1] ?? 0) - (b.at?.[1] ?? 0) || (a.at?.[0] ?? 0) - (b.at?.[0] ?? 0))
  const taken = new Set<string>()
  const bands: { event?: GraphNode; ids: string[] }[] = []
  for (const ev of events) {
    const band: string[] = []
    const add = (id: string) => {
      if (taken.has(id)) return
      taken.add(id)
      band.push(id)
    }
    // What the event runs, in order…
    const queue = [ev.id]
    const ran: string[] = []
    while (queue.length) {
      const id = queue.shift()!
      if (ran.includes(id)) continue
      ran.push(id)
      queue.push(...execNext[id])
    }
    for (const id of ran) add(id)
    // …and the values they read, where they come from.
    const reads = [...ran]
    while (reads.length) {
      const id = reads.pop()!
      for (const f of feeders[id]) {
        if (taken.has(f)) continue
        add(f)
        reads.push(f)
      }
    }
    if (band.length) bands.push({ event: ev, ids: band })
  }
  const rest = [...ids].filter((id) => !taken.has(id))
  if (rest.length) bands.push({ ids: rest })

  // Each band laid out alone, at its own origin.
  const laid: { event?: GraphNode; at: Record<string, [number, number]>; w: number; h: number }[] = []
  for (const band of bands) {
    const inBand = new Set(band.ids)
    const sub: Scope = {
      nodes: scope.nodes.filter((n) => inBand.has(n.id)),
      links: scope.links.filter((l) => inBand.has(pinOf(l.from).node) && inBand.has(pinOf(l.to).node)),
    }
    const at = arrange(sub, shapes)
    const placed = sub.nodes.map((n) => ({ ...n, at: at[n.id] ?? n.at }))
    const b = bounds(placed, shapes)
    if (!b) continue
    // The frame's title above the band, its cards inside.
    const head = band.event ? 72 : 0
    const own: Record<string, [number, number]> = {}
    for (const n of placed) own[n.id] = [Math.round((n.at?.[0] ?? 0) - b.x + 32), Math.round((n.at?.[1] ?? 0) - b.y + head)]
    laid.push({ event: band.event, at: own, w: b.w + 64, h: b.h + head + 32 })
  }

  // The bands in columns, as many as make the whole closest to a screen's shape;
  // each band goes, in order, to the shortest column.
  const GAP = 96
  const pack = (k: number) => {
    const heights = Array(k).fill(0)
    const widths = Array(k).fill(0)
    const where = laid.map((band) => {
      const c = heights.indexOf(Math.min(...heights))
      const y = heights[c]
      heights[c] += band.h + GAP
      widths[c] = Math.max(widths[c], band.w)
      return { c, y }
    })
    const lefts = widths.map((_, c) => widths.slice(0, c).reduce((a, w) => a + w + GAP, 0))
    const w = widths.reduce((a, x) => a + x, 0) + GAP * (k - 1)
    const h = Math.max(...heights) - GAP
    return { where: where.map((p) => ({ x: lefts[p.c], y: p.y })), score: Math.abs(Math.log(w / Math.max(1, h) / 1.6)) }
  }
  let best = pack(1)
  for (let k = 2; k <= Math.min(5, laid.length); k++) {
    const p = pack(k)
    if (p.score < best.score) best = p
  }

  const places: Record<string, [number, number]> = {}
  const frames: GraphComment[] = []
  laid.forEach((band, i) => {
    const { x, y } = best.where[i]
    for (const [id, [px, py]] of Object.entries(band.at)) places[id] = [px + x, py + y]
    if (band.event) frames.push({ text: nameOf(band.event), at: [x, y], size: [Math.round(band.w), Math.round(band.h)] })
  })
  return { places, frames }
}
