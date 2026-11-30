import { t } from '../../../../i18n'
import type { Screen, Widget } from '../model'
import { bindOf } from './tree'

/*
 * Example values for a screen, so that the designer shows it filled rather than
 * with chips: made up from the values it declares and the fields its blocks read
 * (a list of articles whose cards show « article.title » gets three articles with
 * a title each). The author may write their own; they stay in this browser, never
 * in the module.
 */

export type Samples = Record<string, unknown>

/** A bound value read from the examples: "name" or "name.field"; undefined when there is none. */
export function readSample(path: string, scope: Record<string, unknown>): unknown {
  const [name, field] = path.split('.', 2)
  const v = scope[name]
  if (field === undefined) return v
  return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>)[field] : undefined
}

/** The paths a screen's blocks read, each with the list it is repeated on when it reads an element. */
function readsOf(blocks: Widget[]): { fields: Map<string, Set<string>>; elements: Map<string, string>; readBy: Map<string, string> } {
  const fields = new Map<string, Set<string>>() // value or element → fields read
  const elements = new Map<string, string>() // element name → the list it comes from
  const readBy = new Map<string, string>() // field → the property that first reads it
  const visit = (v: unknown, prop: string) => {
    const add = (path: string) => {
      const [name, field] = path.split('.', 2)
      if (!field) return
      if (!fields.has(name)) fields.set(name, new Set())
      fields.get(name)!.add(field)
      if (!readBy.has(field)) readBy.set(field, prop)
    }
    const b = bindOf(v)
    if (b) add(b)
    if (v && typeof v === 'object') for (const x of Object.values(v as Record<string, unknown>)) visit(x, prop)
  }
  const walk = (ws: Widget[]) => {
    for (const w of ws) {
      if (w.repeat) elements.set(w.repeat.as, w.repeat.over)
      for (const [k, v] of Object.entries(w.props ?? {})) visit(v, k)
      walk(w.children ?? [])
    }
  }
  walk(blocks)
  return { fields, elements, readBy }
}

/** A field's example word: the name of the property that shows it (« Titre »), else its own. */
type Words = (field: string) => string

/** A made-up value of a type. */
function exampleOf(type: string, name: string, fields: Set<string> | undefined, i = 0, word: Words = (f) => f): unknown {
  const nice = name.charAt(0).toUpperCase() + name.slice(1).replace(/_/g, ' ')
  switch (type) {
    case 'text':
      return i ? `${nice} ${i}` : nice
    case 'number':
      return 12 + i * 7
    case 'bool':
      return true
    case 'date':
      return new Date(Date.UTC(2026, 10, 8 + i, 20, 30)).toISOString()
    case 'item':
      return undefined
    case 'record':
    case 'json':
    case 'any': {
      const rec: Record<string, unknown> = {}
      for (const f of fields ?? []) {
        const w = word(f)
        rec[f] = `${w.charAt(0).toUpperCase() + w.slice(1).replace(/_/g, ' ')}${i ? ` ${i}` : ''}`
      }
      return rec
    }
  }
  if (type.startsWith('list<')) {
    const elem = type.slice(5, -1)
    return [1, 2, 3].map((n) => (elem === 'text' ? t.server.studio.designer.sampleWords[n - 1] : exampleOf(elem, name, fields, n, word)))
  }
  return undefined
}

/** Example values for every value of the screen; those the author wrote win. */
export function makeSamples(screen: Screen, own: Samples = {}, propLabel?: (prop: string) => string | undefined): Samples {
  const { fields, elements, readBy } = readsOf(screen.blocks)
  const word: Words = (f) => {
    const prop = readBy.get(f)
    return (prop && propLabel?.(prop)) || f
  }
  // The fields read through an element are the fields of its list's records.
  const listFields = new Map<string, Set<string>>()
  for (const [el, list] of elements) {
    const f = fields.get(el)
    if (!f) continue
    if (!listFields.has(list)) listFields.set(list, new Set())
    for (const x of f) listFields.get(list)!.add(x)
  }
  const out: Samples = {}
  for (const v of screen.values ?? []) {
    out[v.name] = v.name in own ? own[v.name] : exampleOf(v.type, v.name, listFields.get(v.name) ?? fields.get(v.name), 0, word)
  }
  return out
}

// i18n-ignore: a storage key
const KEY = 'protoflix.studio.samples'

/** The examples the author wrote, by draft and screen, kept in this browser. */
export function readOwnSamples(draft: string, surface: string): Samples {
  try {
    const all = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, Samples>
    return all[`${draft}/${surface}`] ?? {}
  } catch {
    return {}
  }
}

export function writeOwnSamples(draft: string, surface: string, s: Samples) {
  try {
    const all = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, Samples>
    all[`${draft}/${surface}`] = s
    localStorage.setItem(KEY, JSON.stringify(all))
  } catch {
    // A full or forbidden storage only loses the examples.
  }
}
