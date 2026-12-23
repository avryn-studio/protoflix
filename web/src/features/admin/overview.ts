import type { LucideIcon } from 'lucide-react'
import { AlertTriangle, BellOff, Blocks, Database, HardDrive, PackageCheck, RotateCcw, ScanSearch, Sparkles } from 'lucide-react'
import { jobsByStateResource, optional, serverInfoResource } from '../../api/resources/admin'
import { useEffect } from 'react'
import { useResource } from '../../api/store'
import { health } from '../../data/mock'
import type { PlaybackMode } from '../../data/types'
import { formatRelative, t } from '../../i18n'
import { useAdminSessions } from '../../lib/adminSessions'
import { useCatalog } from '../../lib/catalog'
import { checkIfStale, moduleStoreResource } from '../../lib/moduleStore'
import type { StoreOverview } from '../../lib/moduleStore'
import { useServerDownloads } from '../../lib/downloads'
import { jobsApi, librariesApi, recurringTypes, useServerJobs, useServerLibraries } from '../../lib/serverAdmin'
import type { ApiLibrary, Probe } from '../../lib/serverAdmin'
import { jobLabel } from '../../lib/jobLabel'
import { useLiveJobs, useLiveLibraries, useLiveSessions } from './live'
import { stillFailing } from './jobRuns'
import { phaseOf, UPDATES_ANCHOR_ROUTE, useUpdates } from './updates'
import { metadataSourcesResource } from './serverFeatures'
import type { UpdateStatus } from './updates'
import { destinationsResource, reasonText } from './notificationDestinations'
import type { Destination } from './notificationDestinations'

/*
 * The overview (Gestion › Vue d'ensemble), whatever answers: one shape that
 * the server fills with what it reports, or the demo with its synthetic
 * figures (frontend.md §3.4). The page draws only this shape, so the demo
 * shows exactly what a server would: nothing the server does not report.
 */

export type Tone = 'ok' | 'warn' | 'down'

export type Chip = { label: string; detail: string; tone: Tone; to: string }

export type Attention = {
  id: string
  icon: LucideIcon
  tone: 'warn' | 'danger' | 'info'
  title: string
  detail: string
  action: { label: string; to: string } | { label: string; run: () => Promise<unknown> }
}

/** A playback in progress. */
export type Play = {
  id: string
  mode: PlaybackMode
  /** Said when the playback is not simply playing (paused, starting…). */
  stateLabel?: string
  user: string
  device: string
  title: string
  subtitle?: string
  position: number
  duration: number
  /** A server title (its artwork is read), or a demo picture. */
  itemId?: string
  art?: { name: string; kind: 'still' | 'backdrop' }
}

export type LibraryRow = {
  id: string
  name: string
  kind: ApiLibrary['kind']
  titles: number
  sizeBytes?: number
  /** Sources that do not answer. */
  down: number
  /** A scan running: its progress (0 when not known yet). */
  scan: number | null
  /** When it was last scanned, said for a person (« il y a 3 heures »); absent when never. */
  lastScan?: string
}

export type WorkRow = { id: string; kind: 'download' | 'job'; name: string; progress: number | null; running: boolean }

export type Overview = {
  titles: number
  /** null while the libraries are read. */
  libraries: LibraryRow[] | null
  jobsRunning: number
  downloads: number
  chips: Chip[]
  plays: Probe<Play[]>
  attention: Attention[]
  work: WorkRow[]
  /** Scans every library; null when there is none. */
  scanAll: (() => Promise<unknown>) | null
}

/** Chips and attention rows common to both: storage, tasks, modules. */
function useCommon(o: {
  sources: { id: string; lib: string; path: string; state: string }[]
  failing: { id: string; label: string; error?: { message: string } | null; retry: () => Promise<unknown> }[]
  pending: number
  server: Chip
}) {
  const catalog = useCatalog()
  const tx = t.server.overview
  const tl = tx.live
  const offline = o.sources.filter((s) => s.state !== 'online')
  // A module in error is a problem; one waiting for its settings is optional work the admin may
  // never want (a debrid account they do not have): said in the Modules chip, never raised as a warning.
  const broken = catalog.modules.filter((m) => m.state === 'error')
  const waiting = catalog.modules.filter((m) => m.state === 'needs_setup')

  const attention: Attention[] = [
    ...offline.map((s) => ({
      id: s.id,
      icon: HardDrive,
      tone: (s.state === 'unavailable' ? 'warn' : 'danger') as Attention['tone'],
      title: tl.sourceIssue(s.lib, tl.sourceProblems[s.state] ?? s.state),
      detail: tl.sourceDetail(s.path),
      action: { label: tx.see, to: '/admin/bibliotheques' },
    })),
    ...broken.map((m) => ({
      id: `mod-${m.id}`,
      icon: Blocks,
      tone: 'danger' as const,
      title: tl.moduleIssue(m.name, true),
      detail: m.state_detail ?? tl.moduleWaits,
      action: { label: tx.configure, to: `/admin/modules?module=${encodeURIComponent(m.id)}` },
    })),
    ...o.failing.slice(0, 5).map((j) => ({
      id: j.id,
      icon: AlertTriangle,
      tone: 'danger' as const,
      title: j.label,
      detail: j.error?.message ?? tx.failed,
      action: { label: tx.retry, run: j.retry },
    })),
    ...(o.pending > 0
      ? [{ id: 'matches', icon: ScanSearch, tone: 'info' as const, title: tx.toIdentify(o.pending), detail: tl.matchesDetail, action: { label: tx.identify, to: '/admin/identifier' } }]
      : []),
  ]

  const chips: Chip[] = [
    o.server,
    {
      label: tl.storage,
      detail: o.sources.length === 0 ? tl.noSource : offline.length ? tl.sourcesOffline(offline.length) : tl.sourcesOnline(o.sources.length),
      tone: offline.length ? 'warn' : 'ok',
      to: '/admin/bibliotheques',
    },
    { label: tx.tasks, detail: o.failing.length ? tx.failing(o.failing.length) : tx.noFailure, tone: o.failing.length ? 'warn' : 'ok', to: '/admin/taches' },
    {
      label: tl.modules,
      detail: broken.length
        ? tl.inError(broken.length)
        : [tl.activeModules(catalog.modules.filter((m) => m.state === 'enabled').length), waiting.length ? tl.toConfigure(waiting.length) : ''].filter(Boolean).join(' · '),
      tone: broken.length ? 'down' : 'ok',
      to: '/admin/modules',
    },
  ]
  return { attention, chips }
}

const WEEK = 7 * 86_400_000

/** A release to install, or a recent installation that came back: said where the admin looks first. */
export function updateAttention(s: UpdateStatus, now = Date.now()): Attention[] {
  const ta = t.server.updates.attention
  const to = UPDATES_ANCHOR_ROUTE
  const out: Attention[] = []
  const r = s.last_result
  if (r && !r.ok && now - Date.parse(r.finished_at) < WEEK && (!s.latest || s.latest.version === r.to))
    out.push({ id: 'update-failed', icon: RotateCcw, tone: 'warn', title: ta.failed(r.to), detail: ta.failedDetail, action: { label: t.server.overview.see, to } })
  else if (s.latest && phaseOf(s) === 'available')
    out.push({ id: 'update', icon: Sparkles, tone: 'info', title: ta.available(s.latest.version), detail: ta.availableDetail, action: { label: t.server.overview.see, to } })
  return out
}

/** Installed modules with a newer version: one line, to the module itself when it is alone. */
export function moduleUpdateAttention(o: StoreOverview): Attention[] {
  const ups = o.offers.filter((x) => x.update)
  if (!ups.length) return []
  const ts = t.server.modules.store
  const to = ups.length === 1 ? `/admin/modules?module=${encodeURIComponent(ups[0].id)}` : '/admin/modules' // i18n-ignore: route
  return [{ id: 'module-updates', icon: PackageCheck, tone: 'info', title: ts.dashTitle(ups.length, ups[0].name), detail: ts.dashDetail, action: { label: t.server.overview.see, to } }]
}

/** The places notifications no longer reach: nothing would say it otherwise, since saying it was their job. */
export function destinationAttention(list: Destination[]): Attention[] {
  return list
    .filter((d) => d.enabled && d.state === 'set_aside')
    .map((d) => ({ id: `destination-${d.id}`, icon: BellOff, tone: 'warn', title: t.server.outside.attention(d.name), detail: reasonText(d.error), action: { label: t.server.overview.see, to: '/admin/serveur/notifications' } })) // i18n-ignore: route
}

const FAILED_STATES = 'failed,dead_letter' // i18n-ignore: job states

/** What the server reports, and only that. */
export function useServerOverview(): Overview {
  const { libraries, scans } = useServerLibraries()
  const { jobs, reload } = useServerJobs()
  const downloads = useServerDownloads()
  const info = optional(useResource(serverInfoResource))
  const updates = useUpdates()
  const store = optional(useResource(moduleStoreResource))
  // The server checks its repositories every day when its updates are on: an administrator looking brings that forward.
  const checkOn = updates.state === 'ok' && updates.data.enabled
  const known = store.state === 'ok' ? store.data : null
  useEffect(() => {
    if (checkOn && known) void checkIfStale(known)
  }, [checkOn, known])
  const sourcesSnap = useResource(metadataSourcesResource)
  const destinations = useResource(destinationsResource).data?.destinations
  // Every failure kept (not only the recent ones), less those a later success made up for: the jobs page counts the same.
  const failedJobs = useResource(jobsByStateResource, FAILED_STATES).data?.items
  const sessions = useAdminSessions()
  const tl = t.server.overview.live

  const libs = libraries ?? []
  const all = jobs ?? []
  const running = all.filter((j) => (j.state === 'running' || j.state === 'queued' || j.state === 'retry_wait') && !recurringTypes.has(j.type))
  const activeDl = (downloads?.items ?? []).filter((d) => d.state !== 'completed' && d.state !== 'failed')
  const { attention, chips } = useCommon({
    sources: libs.flatMap((l) => (l.admin?.sources ?? []).map((s) => ({ id: s.id, lib: l.name, path: s.path, state: s.state ?? 'online' }))),
    failing: stillFailing(failedJobs ?? all.filter((j) => j.state === 'failed' || j.state === 'dead_letter'), all)
      .filter((j) => !recurringTypes.has(j.type))
      .map((j) => ({ id: j.id, label: jobLabel(j, libraries).label, error: j.error, retry: () => jobsApi.retry(j.id).then(reload) })),
    pending: libs.reduce((n, l) => n + (l.admin?.pending_matches ?? 0), 0),
    server: {
      label: t.server.overview.server,
      detail: info.state === 'ok' ? `${t.common.brand} ${info.data.version}` : info.state === 'loading' ? '…' : tl.notResponding,
      tone: info.state === 'ok' || info.state === 'loading' ? 'ok' : 'down',
      to: '/admin/serveur',
    },
  })

  if (updates.state === 'ok') attention.unshift(...updateAttention(updates.data))
  if (known) attention.push(...moduleUpdateAttention(known))
  attention.push(...destinationAttention(destinations ?? []))
  // A metadata source that is on and cannot work: the posters and records stop coming.
  for (const f of sourcesSnap.data ?? []) {
    if (f.state !== 'error' && f.state !== 'needs_setup') continue
    const error = f.state === 'error'
    attention.push({
      id: `source-${f.id}`,
      icon: Database,
      tone: error ? 'danger' : 'warn',
      title: tl.moduleIssue(f.name, error),
      detail: f.state_detail ?? tl.moduleWaits,
      action: { label: t.server.overview.configure, to: '/admin/bibliotheques#sources-metadonnees' }, // i18n-ignore: route
    })
  }

  return {
    titles: libs.reduce((n, l) => n + l.item_count, 0),
    libraries:
      libraries === null
        ? null
        : libs.map((l) => {
            const job = scans.find((j) => j.subject?.library_id === l.id && j.state === 'running')
            return {
              id: l.id,
              name: l.name,
              kind: l.kind,
              titles: l.item_count,
              sizeBytes: l.admin?.size_bytes ?? undefined,
              down: (l.admin?.sources ?? []).filter((s) => s.state !== 'online').length,
              scan: job ? (job.progress ?? 0.08) : null,
              lastScan: l.admin?.last_scan_at ? formatRelative(l.admin.last_scan_at) : undefined,
            }
          }),
    jobsRunning: running.length,
    downloads: activeDl.length,
    chips,
    attention,
    plays:
      sessions.status === 'ok'
        ? {
            state: 'ok',
            data: sessions.items.map((p) => ({
              ...p,
              stateLabel: p.stateLabel !== t.server.sessions.states.playing ? p.stateLabel : undefined,
            })),
          }
        : { state: sessions.status },
    work: [
      ...activeDl.slice(0, 3).map((d) => ({ id: d.id, kind: 'download' as const, name: d.name, progress: d.progress, running: true })),
      ...running.slice(0, 5).map((j) => ({ id: j.id, kind: 'job' as const, name: jobLabel(j, libraries).label, progress: j.progress ?? null, running: j.state === 'running' })),
    ],
    scanAll: libs.length ? () => Promise.all(libs.map((l) => librariesApi.scan(l.id, 'incremental'))) : null,
  }
}

/** The demo's synthetic server, in the same shape (no figure a server would not give). */
export function useDemoOverview(): Overview {
  const libraries = useLiveLibraries()
  const jobs = useLiveJobs()
  const sessions = useLiveSessions()
  const running = jobs.filter((j) => j.state === 'running' || j.state === 'queued')
  const { attention, chips } = useCommon({
    sources: libraries.flatMap((l) => l.sources.map((s) => ({ id: s.id, lib: l.name, path: s.path, state: s.state }))),
    failing: jobs.filter((j) => j.state === 'failed' || j.state === 'dead_letter').map((j) => ({ ...j, retry: () => Promise.resolve() })),
    pending: libraries.reduce((n, l) => n + l.pendingMatches, 0),
    server: { label: t.server.overview.server, detail: `${t.common.brand} ${health.version}`, tone: 'ok', to: '/admin/serveur' },
  })
  return {
    titles: libraries.reduce((n, l) => n + l.itemCount, 0),
    libraries: libraries.map((l) => ({
      id: l.id,
      name: l.name,
      kind: l.kind,
      titles: l.itemCount,
      sizeBytes: l.sizeBytes,
      down: l.sources.filter((s) => s.state !== 'online').length,
      scan: l.scan ? l.scan.progress : null,
      lastScan: l.lastScan,
    })),
    jobsRunning: running.length,
    downloads: 0,
    chips,
    attention,
    plays: {
      state: 'ok',
      data: sessions.map((s) => ({
        ...s,
        stateLabel: s.state === 'paused' ? t.server.overview.paused : undefined,
      })),
    },
    work: running.slice(0, 5).map((j) => ({ id: j.id, kind: 'job' as const, name: j.label, progress: j.progress ?? null, running: j.state === 'running' })),
    scanAll: () => new Promise((r) => window.setTimeout(r, 1400)),
  }
}
