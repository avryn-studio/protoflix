import { Archive, BellRing, CircleAlert, Clapperboard, HardDrive, Link2, Network, RefreshCcw, ScanSearch, ShieldCheck, Tag, Workflow } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'

/*
 * Gestion › Serveur: its sections, each with its own address. The map of the
 * overview, the side menu and the console's search all read this list.
 */

export type SectionId = 'general' | 'playback' | 'conversion' | 'storage' | 'guardian' | 'quality' | 'updates' | 'errors' | 'links' | 'backup' | 'notifications' | 'workers'

export const SERVER_ROUTE = '/admin/serveur' // i18n-ignore: route

export const slugs: Record<SectionId, string> = {
  general: 'general', // i18n-ignore: routes below
  playback: 'lecture',
  conversion: 'conversion',
  storage: 'stockage',
  guardian: 'gardien',
  quality: 'qualite',
  updates: 'mises-a-jour',
  errors: 'erreurs',
  links: 'liens',
  backup: 'sauvegarde',
  notifications: 'notifications',
  workers: 'workers',
}

export const icons: Record<SectionId, LucideIcon> = {
  general: Tag,
  playback: Clapperboard,
  conversion: Workflow,
  storage: HardDrive,
  guardian: ShieldCheck,
  quality: ScanSearch,
  updates: RefreshCcw,
  errors: CircleAlert,
  links: Link2,
  backup: Archive,
  notifications: BellRing,
  workers: Network,
}

/** What runs in the machine, and what it is tied to: the two sides of the map. */
export const inside = ['playback', 'conversion', 'storage', 'guardian', 'quality', 'updates', 'errors'] as const satisfies readonly SectionId[]
export const outside = ['links', 'backup', 'notifications', 'workers'] as const satisfies readonly SectionId[]

export type MapId = (typeof inside)[number] | (typeof outside)[number]

export const routeOf = (id: SectionId, rest = '') => `${SERVER_ROUTE}/${slugs[id]}${rest && `/${rest}`}`

const bySlug = new Map(Object.entries(slugs).map(([id, slug]) => [slug, id as SectionId]))

/** The section an address names, and what follows it (a link's id); null: the overview. */
export function sectionOf(splat: string | undefined): { id: SectionId; rest: string } | null {
  const [slug, ...rest] = (splat ?? '').split('/').filter(Boolean)
  const id = bySlug.get(slug ?? '')
  return id ? { id, rest: rest.join('/') } : null
}
