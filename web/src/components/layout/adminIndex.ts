import { Activity, AlertTriangle, BellRing, Blocks, Clapperboard, Cpu, Database, FolderTree, Hand, HardDrive, Languages, LayoutDashboard, Link2, ListChecks, Network, RefreshCcw, ScanSearch, Server, Tag, Users, Workflow } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { health, jobs, libraries, sessions } from '../../data/mock'
import type { AdminSessionView } from '../../lib/adminSessions'
import { household, roleLabel } from '../../lib/household'
import { jobLabel } from '../../lib/jobLabel'
import type { ApiJob, ApiLibrary } from '../../lib/serverAdmin'
import { t } from '../../i18n'

/** One searchable thing in the management console. */
export type AdminEntry = {
  id: string
  group: string
  icon: LucideIcon
  title: string
  meta: string
  to: string
  /** Shown in amber: something needs attention. */
  warn?: boolean
  /** Shown only while this module is on. */
  module?: string
}

const modeLabel = (mode: 'direct_play' | 'remux' | 'transcode') => t.manage.index.modes[mode]

/** Household profiles, read at search time: they change from the Utilisateurs page. */
export const memberEntries = (): AdminEntry[] =>
  household.get().members.map((m) => ({
    id: `user-${m.id}`,
    group: t.manage.index.groups.users,
    icon: Users,
    title: m.name,
    meta: t.manage.index.member(roleLabel[m.role], m.libraries.length, m.remote),
    to: `/admin/utilisateurs?u=${m.id}`,
  }))

type SectionKey = keyof typeof t.manage.index.sections

const sections: { key: SectionKey; to: string; icon: LucideIcon; module?: string }[] = [
  { key: 'overview', to: '/admin', icon: LayoutDashboard },
  { key: 'sessions', to: '/admin/sessions', icon: Activity },
  { key: 'libraries', to: '/admin/bibliotheques', icon: FolderTree },
  { key: 'jobs', to: '/admin/taches', icon: ListChecks },
  { key: 'users', to: '/admin/utilisateurs', icon: Users },
  { key: 'requests', to: '/admin/demandes', icon: Hand },
  { key: 'server', to: '/admin/serveur', icon: Server },
  { key: 'links', to: '/admin/serveur/liens', icon: Link2 },
  { key: 'general', to: '/admin/serveur/general', icon: Tag },
  { key: 'playback', to: '/admin/serveur/lecture', icon: Clapperboard },
  { key: 'conversion', to: '/admin/serveur/conversion', icon: Workflow },
  { key: 'storage', to: '/admin/serveur/stockage', icon: HardDrive },
  { key: 'guardian', to: '/admin/serveur/gardien', icon: HardDrive },
  { key: 'quality', to: '/admin/serveur/qualite', icon: ScanSearch, module: 'library.quality' }, // i18n-ignore: module id
  { key: 'backup', to: '/admin/serveur/sauvegarde', icon: Database },
  { key: 'errors', to: '/admin/serveur/erreurs', icon: AlertTriangle },
  { key: 'outside', to: '/admin/serveur/notifications', icon: BellRing },
  { key: 'workers', to: '/admin/serveur/workers', icon: Network },
  { key: 'downloads', to: '/admin/modules?module=downloads', icon: Blocks },
  { key: 'tv', to: '/admin/modules', icon: Blocks },
  { key: 'freebox', to: '/admin/modules?module=livetv.freebox', icon: Blocks },
  { key: 'debrid', to: '/admin/modules?module=debrid.megadebrid', icon: Blocks },
  { key: 'metadata', to: '/admin/bibliotheques#sources-metadonnees', icon: Database },
  { key: 'translation', to: '/admin/modules?module=subtitles.ai', icon: Languages },
  { key: 'bookTranslation', to: '/admin/modules?module=books.translate', icon: Languages },
  { key: 'updates', to: '/admin/serveur/mises-a-jour', icon: RefreshCcw },
]

/** The console's own pages: the same on a server and in the demo. Their text is read when used. */
export const sectionEntries: AdminEntry[] = sections.map(({ key, to, icon, module }) => ({
  id: `page-${to}`,
  module,
  to,
  icon,
  get group() {
    return t.manage.index.groups.sections
  },
  get title() {
    return t.manage.index.sections[key].title
  },
  get meta() {
    return t.manage.index.sections[key].meta
  },
}))

/** The demo's index (no server): its examples, never shown on a real server. */
export const demoEntries = (): AdminEntry[] => [
  ...libraries.map((l) => ({
    id: `lib-${l.id}`,
    group: t.manage.index.groups.libraries,
    icon: FolderTree,
    title: l.name,
    meta: l.scan ? t.manage.index.scanning : t.manage.libraries.lastScan(l.lastScan),
    to: '/admin/bibliotheques',
    warn: l.sources.some((s) => s.state !== 'online'),
  })),
  ...libraries.flatMap((l) =>
    l.sources.map((s) => ({
      id: `src-${s.id}`,
      group: t.manage.index.groups.libraries,
      icon: HardDrive,
      title: s.path,
      meta: `${l.name} · ${t.manage.index.sourceStates[s.state === 'online' ? 'online' : s.state === 'unavailable' ? 'unavailable' : 'permission_denied']}`,
      to: '/admin/bibliotheques',
      warn: s.state !== 'online',
    })),
  ),

  ...sessions.map((s) => ({
    id: `ses-${s.id}`,
    group: t.manage.index.groups.playback,
    icon: Activity,
    title: `${s.title}${s.subtitle ? ` · ${s.subtitle}` : ''}`,
    meta: `${s.user} · ${s.device} · ${modeLabel(s.mode)}`,
    to: '/admin/sessions',
  })),

  ...jobs.map((j) => ({
    id: `job-${j.id}`,
    group: t.manage.index.groups.jobs,
    icon: j.error ? AlertTriangle : ListChecks,
    title: j.label,
    meta: j.error ? j.error.message : j.id,
    to: '/admin/taches',
    warn: j.state === 'failed' || j.state === 'dead_letter' || j.state === 'retry_wait',
  })),

  ...health.accel.map((a) => ({
    id: `acc-${a.id}`,
    group: t.manage.index.groups.server,
    icon: Cpu,
    title: a.api,
    meta: a.device,
    to: '/admin/serveur',
  })),
  ...health.dependencies.map((d) => ({
    id: `dep-${d.name}`,
    group: t.manage.index.groups.server,
    icon: Server,
    title: d.name,
    meta: d.detail,
    to: '/admin/serveur',
    warn: d.state !== 'ok',
  })),
]

/* ---------- A real server ---------- */

export type ServerIndexData = {
  libraries: ApiLibrary[]
  jobs: ApiJob[]
  sessions: AdminSessionView[]
  accounts: { id: string; display_name: string; role: string; state?: string }[]
}

/** The server's own things, from the data layer: what the admin can actually find there. */
export function serverEntries(d: ServerIndexData): AdminEntry[] {
  return [
    ...d.libraries.map((l) => ({
      id: `lib-${l.id}`,
      group: t.manage.index.groups.libraries,
      icon: FolderTree,
      title: l.name,
      meta: t.manage.index.titles(l.item_count),
      to: '/admin/bibliotheques',
      warn: (l.admin?.sources ?? []).some((s) => s.state !== 'online'),
    })),
    ...d.libraries.flatMap((l) =>
      (l.admin?.sources ?? []).map((s) => ({
        id: `src-${s.id}`,
        group: t.manage.index.groups.libraries,
        icon: HardDrive,
        title: s.path,
        meta: `${l.name} · ${t.manage.index.sourceStates[s.state] ?? s.state}`,
        to: '/admin/bibliotheques',
        warn: s.state !== 'online',
      })),
    ),
    ...d.sessions.map((s) => ({
      id: `ses-${s.id}`,
      group: t.manage.index.groups.playback,
      icon: Activity,
      title: `${s.title}${s.subtitle ? ` · ${s.subtitle}` : ''}`,
      meta: `${s.user} · ${s.device} · ${modeLabel(s.mode)}`,
      to: '/admin/sessions',
    })),
    ...d.jobs.map((j) => ({
      id: `job-${j.id}`,
      group: t.manage.index.groups.jobs,
      icon: j.error ? AlertTriangle : ListChecks,
      title: jobLabel(j, d.libraries).label,
      meta: j.error ? j.error.message : j.state,
      to: '/admin/taches',
      warn: j.state === 'failed' || j.state === 'dead_letter' || j.state === 'retry_wait',
    })),
    ...d.accounts.map((a) => ({
      id: `user-${a.id}`,
      group: t.manage.index.groups.users,
      icon: Users,
      title: a.display_name,
      meta: `${roleLabel[a.role as keyof typeof roleLabel] ?? a.role}${a.state === 'disabled' ? t.manage.index.disabled : ''}`,
      to: '/admin/utilisateurs',
    })),
  ]
}

type ShortcutKey = keyof typeof t.manage.index.shortcuts

/** Shortcuts shown before typing; their label is read when used. */
export const adminShortcuts: { label: string; to: string; icon: LucideIcon }[] = (
  [
    { key: 'failedJobs', to: '/admin/taches', icon: AlertTriangle },
    { key: 'sessions', to: '/admin/sessions', icon: Activity },
    { key: 'scanLibrary', to: '/admin/bibliotheques', icon: FolderTree },
    { key: 'serverState', to: '/admin/serveur', icon: Cpu },
  ] as { key: ShortcutKey; to: string; icon: LucideIcon }[]
).map(({ key, to, icon }) => ({
  to,
  icon,
  get label() {
    return t.manage.index.shortcuts[key]
  },
}))
