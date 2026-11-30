import type { LucideIcon } from 'lucide-react'
import { t } from '../../i18n'
import { iconOf, surfaceIcon } from './icons'
import type { SurfaceSummary } from './types'

/*
 * Whose screen it is (audit V1, 5.3). A module draws with the site's own
 * blocks, so one of its pages could pass for the site's: every page, row,
 * window, form and confirmation of a module says « Module « nom » », and its
 * source when it is not official. A menu entry may not take the name of one
 * of the site's own either.
 */

export type Origin = { name: string; source?: string }

/** A module's name and, when it is not from the official repository, where it comes from. */
export function originOf(module: string, list: readonly SurfaceSummary[]): Origin {
  const s = list.find((x) => x.module === module)
  const name = s?.module_name?.trim() || module
  const source = s?.module_source?.trim()
  return source && source !== 'official' ? { name, source } : { name }
}

/** « Module « Exemple » », with « · non officiel : Dépôt de Léa » when it is not. */
export function originText(o: Origin): string {
  const ts = t.catalog.surfaces
  return o.source ? ts.fromUnofficial(o.name, o.source) : ts.fromModule(o.name)
}

/* Letters of other alphabets drawn like Latin ones: « Соmpte » in Cyrillic passes for « Compte ». */
const LOOKALIKE: Record<string, string> = {
  а: 'a', в: 'b', е: 'e', к: 'k', м: 'm', н: 'h', о: 'o', р: 'p', с: 'c', т: 't', у: 'y', х: 'x', і: 'i', ј: 'j', ѕ: 's', ԁ: 'd', ԛ: 'q', ԝ: 'w',
  α: 'a', β: 'b', ε: 'e', ι: 'i', κ: 'k', ν: 'v', ο: 'o', ρ: 'p', τ: 't', υ: 'u', χ: 'x', // i18n-ignore: look-alike letters
}

/** A label as it reads: no accents, case, spacing, punctuation or look-alike letters. */
export function readsAs(label: string): string {
  return label
    .normalize('NFKD')
    .toLowerCase()
    .replace(/\p{M}/gu, '')
    .replace(/./gu, (c) => LOOKALIKE[c] ?? c)
    .replace(/[^\p{L}\p{N}]+/gu, '')
}

/**
 * Whether a module's label takes one of the site's own (« Compte »,
 * « Téléchargements »), or the product's name. An official module is read
 * before it is published: it may.
 */
export function imitates(label: string, own: readonly string[], source?: string): boolean {
  if (source === 'official') return false
  const r = readsAs(label)
  if (!r) return false
  if (r.includes('protoflix')) return true
  return own.some((o) => readsAs(o) === r)
}

/** The site's own entry names, menu and profile menu, as the visitor reads them now. */
export function ownLabels(): string[] {
  const words = (o: object) => Object.values(o).filter((v): v is string => typeof v === 'string')
  return [...words(t.shell.nav), ...words(t.shell.userMenu)]
}

/** A menu entry's name: the module's own, unless it takes one of the site's; then « Module « nom » ». */
export function menuLabel(s: SurfaceSummary): string {
  if (!imitates(s.label, ownLabels(), s.module_source)) return s.label
  return t.catalog.surfaces.fromModule(s.module_name?.trim() || s.module)
}

/** The site's own marks in its bars (search, notifications, administration): a phone's bar shows icons only. */
const OWN_ICONS = new Set(['search', 'bell', 'settings'])

/**
 * A menu entry's icon: the module's own, unless the entry takes the site's
 * name or one of its marks; then the neutral one. Not for an official module.
 */
export function menuIcon(s: SurfaceSummary): LucideIcon {
  if (s.module_source === 'official') return surfaceIcon(s.icon, s.icon_paths)
  if (imitates(s.label, ownLabels()) || OWN_ICONS.has(s.icon ?? '')) return iconOf()
  return surfaceIcon(s.icon, s.icon_paths)
}
