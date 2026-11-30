import { t } from '../../../i18n'
import { assignable, label } from './model'
import { shapeOf } from './layout'
import type { Shape } from './layout'
import type { Card, GraphNode, NodeInfo, Scope } from './model'

/* How the canvas names and colours pins and types, and sizes the cards. */

/** The family of colours of a type: what a pin and its links are drawn in. */
export function typeKind(type: string): { kind: string; list: boolean } {
  const list = type.startsWith('list<') && type.endsWith('>')
  const inner = list ? type.slice(5, -1) : type
  const kind = inner === 'json' ? 'record' : inner === 'T' ? 'any' : inner
  return { kind: ['exec', 'text', 'number', 'bool', 'date', 'record', 'item', 'blocks', 'secret'].includes(kind) ? kind : 'any', list }
}

/** A pin's name as the author reads it. */
export function pinLabel(name: string, exec?: boolean, type?: string, kind?: string): string {
  const ts = t.server.studio
  // « body » is each element's turn in a loop, but the part being tried in « Essayer ».
  // i18n-ignore: a card's kind
  if (exec && name === 'body' && kind === 'flow.try') return ts.execNames.tryBody ?? name
  if (exec) return ts.execNames[name] ?? name.replace(/_/g, ' ')
  // « item » is a work only when its type says so; elsewhere (a loop), it is the current element.
  if (name === 'item' && type && type !== 'item') return ts.pinNames.element ?? name
  return ts.pinNames[name] ?? name.replace(/_/g, ' ')
}

/** A type as the author reads it. */
export function typeLabel(type: string): string {
  const ts = t.server.studio
  const { list } = typeKind(type)
  const inner = list ? type.slice(5, -1) : type
  if (list) return ts.typeLists[typeKind(inner).kind] ?? ts.listOf(ts.typeNames[inner] ?? inner)
  return ts.typeNames[inner] ?? inner
}

export const titleOf = (n: GraphNode, cards: Record<string, Card>, locale: string) => label(cards[n.card]?.label, locale) || n.card

/** The shape of each card of a scope: shared with the tidying, which needs the sizes. */
export function shapesOf(scope: Scope, infos: Record<string, NodeInfo>, cards: Record<string, Card>, locale: string): Record<string, Shape> {
  const out: Record<string, Shape> = {}
  for (const n of scope.nodes) {
    const info = infos[n.id]
    if (info) out[n.id] = shapeOf(info, cards[n.card], titleOf(n, cards, locale), (name) => pinLabel(name))
  }
  return out
}


/** A wire a new card is picked for: leaving an output (out), or arriving at an input (in). */
export type From = { type: string; exec: boolean; dir?: 'out' | 'in' }

/** Whether a card can take that wire: an input that accepts it, or an output that feeds it. */
export function takes(card: Card, from: From): boolean {
  if (from.dir === 'in') {
    if (from.exec) return !!card.event || (card.exec_outputs ?? []).length > 0
    return (card.outputs ?? []).some((p) => assignable(p.type, from.type))
  }
  if (card.event) return false
  if (from.exec) return !card.pure
  return (card.inputs ?? []).some((p) => assignable(from.type, p.type))
}
