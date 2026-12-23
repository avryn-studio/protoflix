import type { LucideIcon } from 'lucide-react'
import { Archive, Database, HardDrive, Link2Off, Network, ShieldAlert, Workflow } from 'lucide-react'
import type { TranscodePolicyView } from '../../../api/resources/admin'
import { formatBytes, formatNumber, formatRelative, t } from '../../../i18n'
import type { Link } from '../../../lib/federation'
import { headline as backupHeadline } from '../backup'
import type { BackupState } from '../backup'
import type { RecentErrors } from '../errorReports'
import { hardwareOf } from '../format'
import { headline as guardianHeadline } from '../guardian'
import type { GuardianOverview } from '../guardian'
import { healthOf, peerOf } from '../links/linkData'
import type { Destination } from '../notificationDestinations'
import { headline as qualityHeadline } from '../../quality/quality'
import type { QualityOverview } from '../../quality/quality'
import { phaseOf } from '../updates'
import type { UpdateStatus } from '../updates'
import type { Workers } from '../workers'
import { lowDisks } from './report'
import type { Report } from './report'
import { routeOf } from './sections'
import type { MapId } from './sections'

/*
 * What each section of the server says of itself on the map and in the menu,
 * and what asks for a decision. Pure: the hook (useArea) reads, this judges.
 */

/** `quiet`: nothing is set up there, and that is fine. `busy`: it works right now. */
export type Tone = 'ok' | 'quiet' | 'busy' | 'info' | 'warn' | 'danger' | 'unknown'
export type NodeState = { tone: Tone; text: string }

/** What one source answered; undefined while it is read, null when it did not answer. */
type Read<T> = T | null | undefined

export type AreaData = {
  report: Read<Report>
  settings: Read<{ playback_first: boolean; when_too_slow?: string }>
  policy: Read<TranscodePolicyView>
  guardian: Read<GuardianOverview>
  quality: Read<QualityOverview>
  updates: Read<UpdateStatus>
  errors: Read<RecentErrors>
  links: Read<Link[]>
  backup: Read<BackupState>
  destinations: Read<Destination[]>
  workers: Read<Workers>
}

export type Attention = {
  id: string
  icon: LucideIcon
  tone: 'warn' | 'danger' | 'info'
  title: string
  detail: string
  to: string
}

const join = (...parts: (string | false | undefined)[]) => parts.filter(Boolean).join(' · ')

const judges: { [K in MapId]: (d: AreaData) => NodeState | null | undefined } = {
  playback: ({ settings: s }) => {
    const ts = t.server.area.state
    return s && { tone: 'ok', text: join(s.playback_first ? ts.playbackFirst : ts.playbackEqual, s.when_too_slow === 'never_pause' ? ts.neverPause : ts.bestQuality) }
  },

  conversion: ({ report: r, policy }) => {
    const ts = t.server.area.state
    if (!r) return r
    if (r.engine.state === 'broken') return { tone: 'danger', text: ts.engineBroken }
    if (r.engine.state === 'missing') return { tone: 'warn', text: ts.noEngine }
    if (r.database.state === 'down') return { tone: 'danger', text: ts.dbDown }
    const hw = hardwareOf(r.encoding.hardware)
    if (!hw && r.encoding.software !== 'available') return { tone: 'warn', text: ts.encoderFailed }
    const tp = t.server.power
    const mode = policy?.settings.mode
    if (policy?.bench_running) return { tone: 'busy', text: tp.benchButtonRunning }
    return { tone: 'ok', text: join(hw ? hw.name : ts.processor, mode && (mode === 'custom' ? tp.custom : tp.modes[mode]?.name)) }
  },

  storage: ({ report: r }) => {
    const ts = t.server.area.state
    if (!r) return r
    const low = lowDisks(r.storage)[0]
    if (low) return { tone: 'warn', text: ts.freeLow(formatBytes(low.free_bytes ?? 0)) }
    const free = r.storage.filter((s) => s.total_bytes).map((s) => s.free_bytes ?? 0)
    return free.length ? { tone: 'ok', text: ts.free(formatBytes(Math.min(...free))) } : null
  },

  guardian: ({ guardian: g }) => {
    const ts = t.server.area.state
    if (!g) return g
    const h = guardianHeadline(g)
    switch (h.kind) {
      case 'critical':
        return { tone: 'danger', text: ts.alerts(h.count) }
      case 'warnings':
        return { tone: 'warn', text: ts.alerts(h.count) }
      case 'off':
        return { tone: 'quiet', text: ts.guardianOff }
      case 'empty':
        return { tone: 'quiet', text: ts.guardianEmpty }
      case 'first_read':
        return { tone: g.checksums.pass.running && !g.checksums.pass.paused ? 'busy' : 'ok', text: ts.firstRead(`${formatNumber(Math.floor(h.share * 100))} %`) }
      case 'good':
        return { tone: g.checksums.pass.running && !g.checksums.pass.paused ? 'busy' : 'ok', text: ts.watching(h.files, formatNumber(h.files)) }
    }
  },

  // Some findings are only a suspicion: they are there to be read, not an alarm.
  quality: ({ quality: q }) => {
    const ts = t.server.area.state
    if (!q) return q
    switch (qualityHeadline(q)) {
      case 'found':
        return { tone: 'info', text: ts.findings(q.open, formatNumber(q.open)) }
      case 'empty':
        return { tone: 'quiet', text: ts.qualityEmpty }
      case 'first':
        return { tone: q.pass.running ? 'busy' : 'ok', text: ts.checked(formatNumber(q.checked), formatNumber(q.files)) }
      case 'good':
        return { tone: q.pass.running ? 'busy' : 'ok', text: ts.noFinding }
    }
  },

  updates: ({ updates: u }) => {
    const ts = t.server.area.state
    if (!u) return u
    switch (phaseOf(u)) {
      case 'unmanaged':
        return { tone: 'quiet', text: ts.updatesElsewhere }
      case 'unavailable':
        return { tone: 'quiet', text: ts.updatesUnavailable }
      case 'off':
        return { tone: 'quiet', text: ts.updatesOff }
      case 'current':
        return { tone: 'ok', text: ts.upToDate(u.current_version) }
      case 'available':
        return { tone: 'info', text: ts.updateReady(u.latest?.version ?? '') }
      case 'downloading':
        return { tone: 'busy', text: ts.downloading }
      case 'waiting':
        return { tone: 'busy', text: ts.updateWaiting }
      case 'applying':
        return { tone: 'busy', text: ts.updating }
    }
  },

  // The journal is there to be read: a warning in it is no alarm.
  errors: ({ errors: e }) => {
    const ts = t.server.area.state
    if (!e) return e
    const errors = e.groups.filter((g) => g.level === 'ERROR').length
    const warnings = e.groups.length - errors
    return e.groups.length ? { tone: 'info', text: join(errors > 0 && ts.errors(errors), warnings > 0 && ts.warnings(warnings)) } : { tone: 'ok', text: ts.noError }
  },

  links: ({ links: ls }) => {
    const ts = t.server.area.state
    if (!ls) return ls
    if (!ls.length) return { tone: 'quiet', text: ts.noLink }
    const down = ls.filter((l) => ['down', 'dead', 'revoked'].includes(healthOf(l))).length
    return { tone: down ? 'warn' : 'ok', text: join(ts.links(ls.length), down > 0 && ts.linksDown(down)) }
  },

  backup: ({ backup: b }) => {
    const ts = t.server.area.state
    if (!b) return b
    const h = backupHeadline(b)
    switch (h.kind) {
      case 'no_key':
      case 'no_destination':
        return { tone: 'quiet', text: ts.noBackup }
      case 'running':
        return { tone: 'busy', text: ts.backingUp }
      case 'failing':
        return { tone: 'danger', text: ts.backupFailing(h.count) }
      case 'off':
        return { tone: 'quiet', text: ts.backupOff }
      case 'waiting':
        return { tone: 'info', text: ts.backupWaiting }
      case 'good':
        return { tone: 'ok', text: ts.backedUp(formatRelative(h.at)) }
    }
  },

  notifications: ({ destinations: ds }) => {
    const ts = t.server.area.state
    if (!ds) return ds
    if (!ds.length) return { tone: 'quiet', text: ts.noDestination }
    const aside = ds.filter((d) => d.enabled && d.state === 'set_aside').length
    return { tone: aside ? 'warn' : 'ok', text: join(ts.destinations(ds.length), aside > 0 && ts.setAside(aside)) }
  },

  workers: ({ workers: w }) => {
    const ts = t.server.area.state
    if (!w) return w
    if (!w.workers.length) return { tone: 'quiet', text: ts.noWorker }
    return { tone: w.internal_api ? 'ok' : 'warn', text: ts.workers(w.workers.length) }
  },
}

/** A section's line; undefined while it is read. */
export function stateOf(id: MapId, d: AreaData): NodeState | undefined {
  const s = judges[id](d)
  return s === null ? { tone: 'unknown', text: t.server.area.state.unknown } : s
}

/** What asks for a decision, most serious first. Something never set up is not a fault: it stays quiet on the map. */
export function attentions(d: AreaData): Attention[] {
  const ta = t.server.area.attention
  const tl = t.server.machine.live
  const out: Attention[] = []
  const { report: r } = d
  if (r?.database.state === 'down') out.push({ id: 'database', icon: Database, tone: 'danger', title: ta.database, detail: ta.databaseDetail, to: routeOf('conversion') })
  if (r && r.engine.state !== 'ok')
    out.push({
      id: 'engine', // i18n-ignore: row id
      icon: Workflow,
      tone: r.engine.state === 'broken' ? 'danger' : 'warn',
      title: ta.engine,
      detail: r.engine.state === 'broken' ? tl.engineBrokenText(r.engine.path ?? 'FFmpeg') : tl.engineMissingText,
      to: routeOf('conversion'),
    })
  else if (r && !hardwareOf(r.encoding.hardware) && r.encoding.software !== 'available')
    out.push({ id: 'encoder', icon: Workflow, tone: 'warn', title: ta.encoder, detail: tl.softwareFailed, to: routeOf('conversion') })
  for (const s of r ? lowDisks(r.storage) : [])
    out.push({ id: `disk-${s.id}`, icon: HardDrive, tone: 'warn', title: ta.disk(s.label), detail: ta.diskDetail(formatBytes(s.free_bytes ?? 0), formatBytes(s.total_bytes ?? 0)), to: routeOf('storage') })
  const g = d.guardian && guardianHeadline(d.guardian)
  if (g && (g.kind === 'critical' || g.kind === 'warnings'))
    out.push({ id: 'guardian', icon: ShieldAlert, tone: g.kind === 'critical' ? 'danger' : 'warn', title: ta.guardian(g.count), detail: ta.guardianDetail, to: routeOf('guardian') })
  const b = d.backup && backupHeadline(d.backup)
  if (b && b.kind === 'failing') out.push({ id: 'backup', icon: Archive, tone: 'danger', title: ta.backup(b.count), detail: t.server.backup.head.failing(b.count), to: routeOf('backup') })
  for (const l of d.links ?? []) {
    const h = healthOf(l)
    if (h !== 'dead' && h !== 'revoked') continue
    out.push({
      id: `link-${l.id}`,
      icon: Link2Off,
      tone: 'warn',
      title: h === 'dead' ? ta.linkDead(peerOf(l)) : ta.linkRevoked(peerOf(l)),
      detail: h === 'dead' ? t.server.links.route.dead(formatRelative(l.last_seen_at ?? l.created_at)) : ta.linkRevokedDetail,
      to: routeOf('links', l.id),
    })
  }
  if (d.workers && d.workers.workers.length > 0 && !d.workers.internal_api)
    out.push({ id: 'workers', icon: Network, tone: 'warn', title: ta.workers, detail: t.server.workers.noInternalApi, to: routeOf('workers') })
  const weight = { danger: 0, warn: 1, info: 2 }
  return out.sort((a, b) => weight[a.tone] - weight[b.tone])
}
