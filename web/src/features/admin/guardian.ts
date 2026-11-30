import { api } from '../../lib/api'
import type { components } from '../../api/schema'
import { resource } from '../../api/store'

/*
 * Gestion › Gardien de la bibliothèque (ADR 0032): what the page reads, and
 * the few choices it makes from it, kept apart so they can be tested.
 */

type S = components['schemas']
export type GuardianOverview = S['GuardianOverview']
export type GuardianEvent = S['GuardianEvent']
export type GuardianDisk = S['GuardianDisk']
export type GuardianLossDetail = S['GuardianLossDetail']
export type GuardianLossWork = S['GuardianLossWork']

/** The guardian's state; guardian.updated says it changed (no content), a running pass is read every 15 s. */
export const guardianResource = resource<[], GuardianOverview>({
  name: 'guardian',
  fetch: (_, signal) => api<GuardianOverview>('/api/v1/admin/guardian', { signal }), // i18n-ignore: API path
  fresh: 15_000,
  poll: 15_000,
  events: { 'guardian.updated': 'signal' },
})

/** One disk's loss, read when its list is opened. */
export const guardianLossResource = resource<[string], GuardianLossDetail>({
  name: 'guardian-loss',
  fetch: ([disk], signal) => api<GuardianLossDetail>(`/api/v1/admin/guardian/disks/${encodeURIComponent(disk)}/loss`, { signal }), // i18n-ignore: API path
  fresh: 60_000,
  events: { 'guardian.updated': 'signal' },
})

export const guardianApi = {
  verify: () => api<{ job_id: string }>('/api/v1/admin/guardian/verify', { method: 'POST' }), // i18n-ignore: API path
  accept: (file: string) => api<void>(`/api/v1/admin/guardian/files/${encodeURIComponent(file)}/accept`, { method: 'POST' }), // i18n-ignore: API path
  acknowledge: (alert: string) => api<void>(`/api/v1/admin/guardian/alerts/${encodeURIComponent(alert)}/acknowledge`, { method: 'POST' }), // i18n-ignore: API path
}

/** What the band at the top says, most urgent first. */
export type Headline =
  | { kind: 'critical'; count: number }
  | { kind: 'warnings'; count: number }
  | { kind: 'off' }
  | { kind: 'empty' }
  | { kind: 'first_read'; share: number; leftBytes: number }
  | { kind: 'good'; files: number }

export function headline(ov: GuardianOverview): Headline {
  const critical = ov.alerts.filter((a) => a.severity === 'critical').length
  if (critical > 0) return { kind: 'critical', count: critical }
  const warnings = ov.alerts.filter((a) => a.severity === 'warning').length
  if (warnings > 0) return { kind: 'warnings', count: warnings }
  const c = ov.checksums
  if (!c.enabled) return { kind: 'off' }
  if (c.files === 0) return { kind: 'empty' }
  if (c.hashed < c.files) {
    return { kind: 'first_read', share: c.bytes > 0 ? c.hashed_bytes / c.bytes : c.hashed / c.files, leftBytes: Math.max(0, c.bytes - c.hashed_bytes) }
  }
  return { kind: 'good', files: c.hashed }
}

/** The fullest volume of a disk: its share of free space, when known. */
export function freeShare(d: GuardianDisk): { free: number; total: number; share: number } | null {
  let worst: { free: number; total: number; share: number } | null = null
  for (const v of d.health.volumes) {
    if (v.free_bytes == null || !v.total_bytes) continue
    const share = v.free_bytes / v.total_bytes
    if (!worst || share < worst.share) worst = { free: v.free_bytes, total: v.total_bytes, share }
  }
  return worst
}

export type SmartState = 'ok' | 'failing' | 'unavailable' | 'not_read' | 'none'

/** SMART as the card says it: a physical disk has it or should; a share or a volume has none. */
export function smartState(d: GuardianDisk): SmartState {
  const s = d.health.smart
  if (!s) return d.kind === 'disk' ? 'not_read' : 'none'
  if (s.passed === false) return 'failing'
  if (s.passed === true) return 'ok'
  return 'unavailable'
}

/** Whether to say that SMART needs the optional timer: physical disks, none read. */
export function smartNeedsSetup(disks: GuardianDisk[]): boolean {
  const physical = disks.filter((d) => d.kind === 'disk' && d.state === 'present')
  return physical.length > 0 && physical.every((d) => !d.health.smart)
}

export function isReadOnly(d: GuardianDisk): boolean {
  return Boolean(d.health.read_only) || d.health.volumes.some((v) => v.read_only)
}

/** Disks whose volumes are known to be redundant are shown so; the rest by their own words. */
export const diskOrder = (a: GuardianDisk, b: GuardianDisk) =>
  Number(b.state === 'absent') - Number(a.state === 'absent') || b.alerts - a.alerts || b.loss.lost - a.loss.lost || a.label.localeCompare(b.label)
