import type { components } from '../../api/schema'

/*
 * The "several cards at once" settings (ADR 0061 § 6), as pure steps: each
 * change makes the next body for PUT /admin/transcoding/placement.
 */

export type Placement = components['schemas']['TranscodePlacement']
export type PlacementView = components['schemas']['TranscodePlacementView']
export type ChainView = PlacementView['chains'][number]

/** The preference order shown: the saved one, then what it leaves out in the default order. */
export function effectiveOrder(view: Pick<PlacementView, 'settings' | 'default_order'>): string[] {
  const saved = view.settings.order ?? []
  const base = saved.length ? saved : view.default_order
  return [...new Set([...base, ...view.default_order])]
}

/** The order with the chain at `index` moved one step up (-1) or down (+1); unchanged at an end. */
export function moveInOrder(order: string[], index: number, step: -1 | 1): string[] {
  const to = index + step
  if (index < 0 || index >= order.length || to < 0 || to >= order.length) return order
  const next = [...order]
  ;[next[index], next[to]] = [next[to], next[index]]
  return next
}

/** A chain used or set aside. */
export function withEnabled(p: Placement, name: string, on: boolean): Placement {
  const rest = (p.disabled ?? []).filter((n) => n !== name)
  return { ...p, disabled: on ? rest : [...rest, name] }
}

/** A chain's most conversions; null gives it back its measured capacity. */
export function withMaxEncodes(p: Placement, name: string, max: number | null): Placement {
  const next = { ...(p.max_encodes ?? {}) }
  if (max === null) delete next[name]
  else next[name] = max
  return { ...p, max_encodes: next }
}

/**
 * What the number field holds, read: null when empty, undefined when not a
 * value the server takes: 1 to 64, and no more than the quick bench measured
 * the chain holding (`most`, ADR 0062).
 */
export function parseMaxEncodes(text: string, most = 64): number | null | undefined {
  const s = text.trim()
  if (!s) return null
  if (!/^\d+$/.test(s)) return undefined
  const n = Number(s)
  return n >= 1 && n <= Math.min(64, most) ? n : undefined
}

/** The most conversions a chain may be given: what the bench measured, else 64. */
export function mostPlaces(c: Pick<ChainView, 'max_places'>): number {
  return c.max_places > 0 ? Math.min(c.max_places, 64) : 64
}
