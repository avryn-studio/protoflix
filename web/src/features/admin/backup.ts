import { errorText } from '../../api/errors'
import type { components } from '../../api/schema'
import { invalidate, resource } from '../../api/store'
import { t } from '../../i18n'
import { ApiError, api } from '../../lib/api'

/*
 * Gestion › Serveur › Sauvegarde hors site (ADR 0070): what the page reads,
 * what it does, and what it says first, kept apart so they can be tested.
 */

type S = components['schemas']
export type BackupState = S['BackupState']
export type BackupDestination = S['BackupDestination']
export type BackupSchedule = S['BackupSchedule']
export type DestinationInput = S['BackupDestinationInput']

const BASE = '/api/v1/admin/backup' // i18n-ignore: API path

export const backupResource = resource<[], BackupState>({
  name: 'backup',
  fetch: (_, signal) => api<BackupState>(BASE, { signal }),
  fresh: 15_000,
  poll: 30_000,
  events: { 'backup.updated': 'signal' },
})

const change = <T>(path: string, init: { method: string; body?: unknown }) => api<T>(BASE + path, init).finally(() => invalidate(backupResource))

export const backupApi = {
  setKey: (recovery_key: string, password: string) => change<BackupState>('/key', { method: 'PUT', body: { recovery_key, password } }),
  checkKey: (recovery_key: string) => api<{ id: string; matches: boolean }>(`${BASE}/key/check`, { method: 'POST', body: { recovery_key } }),
  schedule: (body: BackupSchedule) => change<BackupState>('/schedule', { method: 'PUT', body }),
  save: (id: string | null, body: DestinationInput) =>
    id ? change<BackupState>(`/destinations/${encodeURIComponent(id)}`, { method: 'PUT', body }) : change<BackupState>('/destinations', { method: 'POST', body }),
  remove: (id: string) => change<BackupState>(`/destinations/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  run: () => change<{ job_id: string }>('/run', { method: 'POST' }),
}

/** Why a backup or a destination failed, in the person's language. */
export function reasonText(reason: string): string {
  const reasons: Record<string, string> = t.server.backup.reasons
  return reasons[reason] ?? t.server.backup.reasons.write_failed
}

export function backupError(err: unknown): string {
  const tb = t.server.backup
  if (err instanceof ApiError && err.code?.startsWith('backup_')) {
    const code = err.code.slice('backup_'.length)
    const known: Record<string, string> = { bad_key: tb.badKey, destination_exists: tb.exists, no_key: tb.noKey, no_destination: tb.noDestination, bad_settings: tb.badSettings }
    return known[code] ?? reasonText(code)
  }
  return errorText(err, 'accounts')
}

/** What the band at the top says: what is missing first, then what fails. */
export type Headline = { kind: 'no_key' } | { kind: 'no_destination' } | { kind: 'running' } | { kind: 'failing'; count: number } | { kind: 'off' } | { kind: 'waiting' } | { kind: 'good'; at: string }

export function headline(s: BackupState): Headline {
  if (!s.key) return { kind: 'no_key' }
  if (s.destinations.length === 0) return { kind: 'no_destination' }
  if (s.running) return { kind: 'running' }
  const failing = s.destinations.filter((d) => d.failures > 0).length
  if (failing > 0) return { kind: 'failing', count: failing }
  if (!s.schedule.enabled) return { kind: 'off' }
  const done = s.destinations.map((d) => d.last_success_at)
  if (done.some((at) => !at)) return { kind: 'waiting' }
  // The one served longest ago: what the band promises holds for all.
  return { kind: 'good', at: (done as string[]).sort()[0] }
}
