import type { Graph, GraphLink, GraphNode, Param } from './model'
import { pinOf, scopeOf, withScope } from './model'

/*
 * Cards become a function (« Faire une fonction de ces cartes »), as Unreal's
 * « Collapse to Function »: the cards go into a new function, and a call takes
 * their place. What crossed the edge of the selection becomes the function's
 * pins: a value read from outside, an input; a value read outside, an output;
 * the execution enters by « exec » and leaves by « then ».
 */

export type Extracted = { graph: Graph; call: string; name: string }
export type NotExtracted = { why: 'starts' | 'no_exec' | 'many_entries' | 'many_exits' }

const isExec = (l: GraphLink) => pinOf(l.to).pin === 'exec'

/** A name for a pin: lower case, free in its list. */
function pinName(wish: string, taken: Set<string>): string {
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

export function extractFunction(
  g: Graph,
  fn: string,
  ids: string[],
  /** The type of an output, as the check gives it. */
  typeOf: (node: string, pin: string) => string | undefined,
): Extracted | NotExtracted {
  const scope = scopeOf(g, fn)
  const inside = new Set(ids)
  const nodes = scope.nodes.filter((n) => inside.has(n.id))
  // A starting point, an ending of the main graph or a function's own edges stay where they are.
  // i18n-ignore: card kinds and pins
  if (nodes.some((n) => n.card.startsWith('event.') || n.card.startsWith('return.') || n.card.startsWith('function.entry') || n.card === 'function.return')) {
    return { why: 'starts' }
  }
  const links = scope.links
  const crossesIn = links.filter((l) => !inside.has(pinOf(l.from).node) && inside.has(pinOf(l.to).node))
  const crossesOut = links.filter((l) => inside.has(pinOf(l.from).node) && !inside.has(pinOf(l.to).node))
  const execIn = crossesIn.filter(isExec)
  const execOut = crossesOut.filter(isExec)
  const entries = new Set(execIn.map((l) => l.to))
  const exits = new Set(execOut.map((l) => l.from))
  // A call runs once: one way in, one way out.
  if (entries.size === 0) return { why: 'no_exec' }
  if (entries.size > 1) return { why: 'many_entries' }
  if (exits.size > 1) return { why: 'many_exits' }

  const name = pinName('fonction', new Set((g.functions ?? []).map((f) => f.name)))
  const inputs: Param[] = []
  const outputs: Param[] = []
  const inNames = new Set<string>()
  const outNames = new Set<string>()
  const inOf = new Map<string, string>() // an outside output → the input that brings it
  const outOf = new Map<string, string>() // an inside output → the output that takes it out
  for (const l of crossesIn.filter((x) => !isExec(x))) {
    if (inOf.has(l.from)) continue
    const n = pinName(pinOf(l.to).pin, inNames)
    inOf.set(l.from, n)
    inputs.push({ name: n, type: typeOf(pinOf(l.from).node, pinOf(l.from).pin) ?? 'any' })
  }
  for (const l of crossesOut.filter((x) => !isExec(x))) {
    if (outOf.has(l.from)) continue
    const n = pinName(pinOf(l.from).pin, outNames)
    outOf.set(l.from, n)
    outputs.push({ name: n, type: typeOf(pinOf(l.from).node, pinOf(l.from).pin) ?? 'any' })
  }

  // Inside: the cards where they stood, between the entry and the return.
  const xs = nodes.map((n) => n.at?.[0] ?? 0)
  const ys = nodes.map((n) => n.at?.[1] ?? 0)
  const left = Math.min(...xs)
  const right = Math.max(...xs)
  const top = Math.min(...ys)
  const moved: GraphNode[] = nodes.map((n) => ({ ...n, at: [(n.at?.[0] ?? 0) - left + 320, (n.at?.[1] ?? 0) - top + 40] as [number, number] }))
  // i18n-ignore: card kinds and pins
  const body: GraphNode[] = [{ id: 'entry', card: 'function.entry', at: [0, 40] }, ...moved]
  const bodyLinks: GraphLink[] = links.filter((l) => inside.has(pinOf(l.from).node) && inside.has(pinOf(l.to).node))
  // i18n-ignore: card kinds and pins
  bodyLinks.push({ from: 'entry.then', to: [...entries][0] })
  for (const l of crossesIn.filter((x) => !isExec(x))) bodyLinks.push({ from: `entry.${inOf.get(l.from)}`, to: l.to })
  if (exits.size || outputs.length) {
    // i18n-ignore: card kinds and pins
    body.push({ id: 'ret', card: 'function.return', at: [right - left + 320 + 360, 40] })
    if (exits.size) bodyLinks.push({ from: [...exits][0], to: 'ret.exec' })
    for (const [from, out] of outOf) bodyLinks.push({ from, to: `ret.${out}` })
  }

  // Outside: the call where the cards were, wired as they were.
  const taken = new Set(scope.nodes.map((n) => n.id))
  let call = 'call'
  for (let i = 2; taken.has(call); i++) call = `call_${i}`
  const cx = Math.round(xs.reduce((a, b) => a + b, 0) / xs.length)
  const cy = Math.round(ys.reduce((a, b) => a + b, 0) / ys.length)
  const outside: GraphLink[] = links.filter((l) => !inside.has(pinOf(l.from).node) && !inside.has(pinOf(l.to).node))
  for (const l of execIn) outside.push({ from: l.from, to: `${call}.exec` })
  for (const l of execOut) outside.push({ from: `${call}.then`, to: l.to })
  for (const [from, input] of inOf) outside.push({ from, to: `${call}.${input}` })
  for (const l of crossesOut.filter((x) => !isExec(x))) outside.push({ from: `${call}.${outOf.get(l.from)}`, to: l.to })
  // A link that came twice into the call (an exec from two places) stays once.
  const seen = new Set<string>()
  const unique = outside.filter((l) => {
    const k = `${l.from}>${l.to}`
    if (seen.has(k)) return false
    seen.add(k)
    return true
  })

  const withCall = withScope(g, fn, (sc) => ({
    ...sc,
    // i18n-ignore: card kinds and pins
    nodes: [...sc.nodes.filter((n) => !inside.has(n.id)), { id: call, card: 'function.call', config: { function: name }, at: [cx, cy] }],
    links: unique,
  }))
  const graph: Graph = {
    ...withCall,
    functions: [...(withCall.functions ?? []), { name, inputs, outputs, nodes: body, links: bodyLinks }],
  }
  return { graph, call, name }
}
