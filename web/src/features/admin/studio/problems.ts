import { t } from '../../../i18n'
import type { Check } from './api'
import { explain } from './explain'
import type { Why } from './explain'

/** What keeps the module from passing, said for its author, each with where to fix it. */
export type Problem = { message: string; why: Why; node?: string; function?: string; tab?: 'module'; screen?: string; widget?: string }

/** How cards are named: by their title in a function's graph, and a kind by its label. */
export type Namer = (fn: string) => { card: (id: string) => string; kind: (kind: string) => string }

const plain: Namer = () => ({ card: (id) => id, kind: (k) => k })

/** The problems of a check: the manifest, the capabilities, the graph and every card. */
export function problemsOf(check: Check | null, names: Namer = plain): Problem[] {
  if (!check) return []
  const ts = t.server.studio.check
  const out: Problem[] = []
  if (check.manifest_error) {
    const message = ts.manifest(check.manifest_error)
    out.push({ message, why: { text: message }, tab: 'module' })
  }
  const seen = new Set<string>()
  for (const [fn, nodes] of Object.entries(check.nodes ?? {})) {
    for (const [id, info] of Object.entries(nodes)) {
      if (!info.error) continue
      seen.add(`${fn}/${id}`)
      out.push({ message: info.error.message, why: explain(info.error, names(fn)), node: id, function: fn })
    }
  }
  const e = check.error
  if (e && !(e.node && seen.has(`${e.function ?? ''}/${e.node}`)))
    out.push({ message: e.message, why: explain(e, names(e.function ?? '')), node: e.node, function: e.function, screen: e.screen, widget: e.widget })
  if (check.capabilities_error) out.push({ message: ts.capabilities, why: { text: ts.capabilities }, tab: 'module' })
  return out
}
