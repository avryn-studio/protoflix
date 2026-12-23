import { ArrowDownToLine, Cpu, Database, Globe, Hand, HardDrive, HeartHandshake, Languages, Music, Package, Plug, Radio, Router, ScanSearch, Stethoscope, Users, Zap } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import type { KeyboardEvent } from 'react'
import { t } from '../../i18n'
import { hostLabel } from './offerWords'
import type { Module, ModuleCategory, ModuleState } from '../../lib/catalog'

export const categoryLabel = (c: ModuleCategory): { title: string; hint: string } => t.server.modules.categories[c]

/** Each module's mark: an icon on its own colour. */
const look: Record<string, { icon: LucideIcon; hue: string }> = {
  downloads: { icon: ArrowDownToLine, hue: 'var(--hue-downloads)' },
  'debrid.megadebrid': { icon: Zap, hue: 'var(--hue-debrid)' },
  'livetv.freebox': { icon: Router, hue: 'var(--hue-freebox)' },
  'livetv.iptv': { icon: Radio, hue: 'var(--hue-iptv)' },
  music: { icon: Music, hue: 'var(--hue-music)' },
  'library.quality': { icon: ScanSearch, hue: 'var(--hue-system)' },
  'playback.doctor': { icon: Stethoscope, hue: 'var(--hue-system)' },
  'playback.together': { icon: Users, hue: 'var(--hue-personal)' },
  'subtitles.ai': { icon: Languages, hue: 'var(--hue-tmdb)' },
  'books.translate': { icon: Languages, hue: 'var(--hue-books)' },
  welcome: { icon: HeartHandshake, hue: 'var(--hue-personal)' },
  requests: { icon: Hand, hue: 'var(--hue-personal)' },
}

/** A module on offer: its own mark when it is one ProtoFlix knows, else its category's. */
const categoryLook: Record<string, { icon: LucideIcon; hue: string }> = {
  acquisition: { icon: ArrowDownToLine, hue: 'var(--hue-downloads)' },
  live_tv: { icon: Radio, hue: 'var(--hue-iptv)' },
  metadata: { icon: Database, hue: 'var(--hue-tmdb)' },
  music: { icon: Music, hue: 'var(--hue-music)' },
  system: { icon: Cpu, hue: 'var(--hue-system)' },
}
export const offerLook = (o: { id: string; category: string }) => look[o.id] ?? categoryLook[o.category] ?? { icon: Package, hue: 'var(--hue-private)' }

/** A module's mark: its own, else its category's (a module from a repository ProtoFlix does not know). */
export const lookOf = (m: Module) => offerLook(m)

/** Modules that ask for the administrator's hand: a setting missing, or a fault. */
export const needsAttention = (m: Module) => m.state === 'needs_setup' || m.state === 'error'

/**
 * The engine of the modules made without code: installed, it serves them by
 * itself. Its own switch decides nothing, so it is not shown as « off ».
 */
// i18n-ignore: a module's id
export const isEngine = (m: Pick<Module, 'id'>) => m.id === 'engine.blueprint'

export const stateLabel = (s: ModuleState): string => t.server.modules.states[s]

/** What a module does once on, shown before it is switched on. */
export function capabilityRows(m: Pick<Module, 'capabilities'>) {
  const c = m.capabilities ?? {}
  const tc = t.server.modules.capabilities
  return [
    ...(c.network ?? []).map((n) => ({ icon: Globe, text: tc.contacts(hostLabel(n.host)), why: n.why })),
    ...(c.listens ?? []).map((l) => ({ icon: Plug, text: tc.opens(l.port), why: l.why })),
    ...(c.processes ?? []).map((p) => ({ icon: Cpu, text: tc.runs(p), why: '' })),
    ...(c.storage ?? []).map((s) => ({ icon: HardDrive, text: tc.writes(s), why: '' })),
  ]
}

/*
 * Modules that need more than their generic settings: an account to link,
 * a box to pair. Their own screen opens right after they are switched on,
 * and lives in the module's panel afterwards.
 */
export type SetupInfo = {
  /** Step title in the activation flow. */
  title: string
  lead: string
  /** Generic settings the dedicated screen already covers (hidden from the form). */
  keys: string[]
  /** Its step in the activation flow, its section in the detail, and the button that switches it on with it. */
  step: string
  section: string
  enable: string
}

const setupKeys: Record<string, string[]> = {
  'debrid.megadebrid': ['token', 'torrents', 'hosters'],
  'livetv.freebox': [],
  // Its playlists are its set-up: added, refreshed and removed from its detail.
  'livetv.iptv': [],
  // Keys and address are the subtitles', shown with its own choice of provider and model.
  'books.translate': ['provider', 'claude_model', 'other_model'],
  // Its provider decides which settings are shown.
  'subtitles.ai': ['provider', 'claude_key', 'claude_model', 'openai_key', 'openai_model', 'other_url', 'other_model', 'other_key'],
}

export function setupOf(id: string): SetupInfo | undefined {
  const keys = setupKeys[id]
  return keys ? { ...t.server.modules.setup[id], keys } : undefined
}

/** Where to go once a module is ready. */
const nextTo: Record<string, string> = {
  downloads: '/telechargements',
  'debrid.megadebrid': '/telechargements',
  'livetv.freebox': '/tv',
  'library.quality': '/admin/serveur/qualite',
  'playback.doctor': '/admin/sessions',
  'playback.together': '/ensemble',
  'subtitles.ai': '/films',
  'books.translate': '/livres',
  welcome: '/admin/utilisateurs',
  requests: '/admin/demandes',
}

/** What to do once a module is ready. */
export function nextOf(id: string): { text: string; to?: string; label?: string } | undefined {
  const text = t.server.modules.next[id]
  return text ? { ...text, to: nextTo[id] } : undefined
}

/** Where a module's missing piece is set up, when that is not in its own settings: « Demandes » needs a source of films. */
export const elsewhereOf = (m: Module) =>
  // i18n-ignore: a module's id, an address
  m.id === 'requests' && m.state === 'needs_setup' ? { to: `/admin/bibliotheques#${SOURCES_ANCHOR}`, label: t.server.modules.setUpTmdb } : undefined

/** The metadata sources, in the page of the libraries. */
export const SOURCES_ANCHOR = 'sources-metadonnees' // i18n-ignore: anchor

/** Generic settings shown for a module (those its own screen covers are left out). */
export const genericSettings = (m: Module) => m.settings.filter((s) => !setupOf(m.id)?.keys.includes(s.key))

/**
 * The arrows go from tile to tile across every family of the page: ← → in
 * reading order, ↑ ↓ to the tile above or below. They move the focus only;
 * Entrée opens.
 */
export function moveInWall(e: KeyboardEvent<HTMLElement>) {
  const keys = ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown']
  if (!keys.includes(e.key)) return
  const here = document.activeElement as HTMLElement | null
  if (!here?.matches('[data-row]')) return
  const page = here.closest('[data-wall]') ?? document
  const all = [...page.querySelectorAll<HTMLElement>('[data-row]')]
  const i = all.indexOf(here)
  let next: HTMLElement | undefined
  if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') next = all[i + (e.key === 'ArrowRight' ? 1 : -1)]
  else {
    // The nearest tile on the next row up or down, by its centre.
    const box = (el: HTMLElement) => el.closest('li')!.getBoundingClientRect()
    const from = box(here)
    const x = from.left + from.width / 2
    const down = e.key === 'ArrowDown'
    const rows = all.filter((el) => (down ? box(el).top > from.top + 4 : box(el).top < from.top - 4))
    if (rows.length) {
      const edge = down ? Math.min(...rows.map((el) => box(el).top)) : Math.max(...rows.map((el) => box(el).top))
      next = rows.filter((el) => Math.abs(box(el).top - edge) < 4).sort((a, b) => Math.abs(box(a).left + box(a).width / 2 - x) - Math.abs(box(b).left + box(b).width / 2 - x))[0]
    }
  }
  if (!next) return
  e.preventDefault()
  next.focus()
}
