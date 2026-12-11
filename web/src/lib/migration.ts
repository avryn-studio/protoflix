import type { components } from '../api/schema'
import { api, ApiError } from './api'
import { errorText } from '../api/errors'
import { t } from '../i18n'

/*
 * Migration from another media server (ADR 0031): a dry run, then the
 * import, with the same request. The source's API key travels with each
 * request and is never stored, here or on the server.
 */

export type MigrationRequest = components['schemas']['MigrationRequest']
export type MigrationReport = components['schemas']['MigrationReport']
export type PathMap = components['schemas']['MigrationPathMap']

export const previewMigration = (req: MigrationRequest) => api<MigrationReport>('/api/v1/admin/migration/preview', { method: 'POST', body: req }).then(whole)
export const runMigration = (req: MigrationRequest) => api<MigrationReport>('/api/v1/admin/migration/import', { method: 'POST', body: req }).then(whole)

/** The report with its lists: the server may send null for an empty one (everything matched, no rewrite). */
export function whole(r: MigrationReport): MigrationReport {
  return {
    ...r,
    path_map: r.path_map ?? [],
    unmatched: r.unmatched ?? [],
    users: r.users ?? [],
    // A server older than locked metadata sends none.
    locked: r.locked ?? { total: 0, matched: 0 },
    written: { ...r.written, locked: r.written?.locked ?? 0 },
    libraries: (r.libraries ?? []).map((l) => ({ ...l, folders: l.folders ?? [] })),
  }
}

/** A refusal of the migration, for a person: the source's own reasons first, with its name (« Emby »). */
export function migrationError(e: unknown, source: string): string {
  if (e instanceof ApiError && e.code in t.migration.errors) return t.migration.errors[e.code as keyof typeof t.migration.errors](source)
  return errorText(e)
}

/** The request's path map: rows left empty are dropped. */
export function pathMapOf(rows: PathMap[]): PathMap[] {
  return rows.filter((r) => r.from.trim() && r.to.trim()).map((r) => ({ from: r.from.trim(), to: r.to.trim() }))
}
