import { ArrowDownToLine, Cpu, Database, Globe, HardDrive, HeartHandshake, Music, Package, Plug, Radio, Router, Stethoscope, Users, Zap } from 'lucide-react'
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
  'playback.doctor': { icon: Stethoscope, hue: 'var(--hue-system)' },
  'playback.together': { icon: Users, hue: 'var(--hue-personal)' },
  welcome: { icon: HeartHandshake, hue: 'var(--hue-personal)' },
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
  'playback.doctor': '/admin/sessions',
  'playback.together': '/ensemble',
  welcome: '/admin/utilisateurs',
}

/** What to do once a module is ready. */
export function nextOf(id: string): { text: string; to?: string; label?: string } | undefined {
  const text = t.server.modules.next[id]
  return text ? { ...text, to: nextTo[id] } : undefined
}

/** Generic settings shown for a module (those its own screen covers are left out). */
export const genericSettings = (m: Module) => m.settings.filter((s) => !setupOf(m.id)?.keys.includes(s.key))

/**
 * ↑ and ↓ go from row to row in a list of modules, and show the one reached
 * (its button is pressed, as a click would).
 */
export function moveInList(e: KeyboardEvent<HTMLElement>) {
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  const rows = [...e.currentTarget.querySelectorAll<HTMLButtonElement>('[data-row]')]
  const i = rows.indexOf(document.activeElement as HTMLButtonElement)
  if (i < 0) return
  const next = rows[e.key === 'ArrowDown' ? Math.min(rows.length - 1, i + 1) : Math.max(0, i - 1)]
  e.preventDefault()
  next.focus()
  next.click()
}
