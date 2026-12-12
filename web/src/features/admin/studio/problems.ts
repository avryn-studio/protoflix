import { t } from '../../../i18n'
import type { Check, Manifest } from './api'
import { explain } from './explain'
import type { Why } from './explain'

/** What keeps the module from passing, said for its author, each with where to fix it. */
export type Problem = { message: string; why: Why; node?: string; function?: string; tab?: 'module'; field?: string; screen?: string; widget?: string }

/** How cards are named: by their title in a function's graph, and a kind by its label. */
export type Namer = (fn: string) => { card: (id: string) => string; kind: (kind: string) => string }

const plain: Namer = () => ({ card: (id) => id, kind: (k) => k })

/** The addresses the author has not yet explained: each with its sentence and its field in the Module tab. */
function unexplained(m: Manifest | undefined): { text: string; field: string }[] {
  const ts = t.server.studio.check
  const caps = m?.capabilities
  if (!caps) return []
  const out = (caps.network_hosts ?? []).filter((h) => !h.why.trim()).map((h) => ({ text: ts.whyHost(h.host), field: whyField(h.host) }))
  if (caps.network_configured && !caps.network_configured.why.trim()) out.push({ text: ts.whyConfigured(caps.network_configured.setting), field: whyField('configured') })
  if (caps.network_public && !caps.network_public.why.trim()) out.push({ text: ts.whyPublic, field: whyField('public') })
  return out
}

/** The id of a « why » field, to lead there. */
export const whyField = (of: string) => `why-${of}`

/** The problems of a check: the manifest, the capabilities, the graph and every card. */
export function problemsOf(check: Check | null, names: Namer = plain, manifest?: Manifest): Problem[] {
  if (!check) return []
  const ts = t.server.studio.check
  const out: Problem[] = []
  const missing = unexplained(manifest)
  // i18n-ignore: the server's message about an empty « why », said again with the field's name
  const aboutWhy = /: say why /.test(check.manifest_error ?? '')
  if ((aboutWhy || check.capabilities_error) && missing.length)
    for (const m of missing) out.push({ message: m.text, why: { text: m.text, fix: ts.whyFix }, tab: 'module', field: m.field })
  else if (aboutWhy) out.push({ message: ts.capabilities, why: { text: ts.capabilities }, tab: 'module' })
  else if (check.manifest_error) {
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
  if (check.capabilities_error && !missing.length) out.push({ message: ts.capabilities, why: { text: ts.capabilities }, tab: 'module' })
  return out
}
