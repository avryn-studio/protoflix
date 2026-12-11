import { api } from '../../lib/api'
import type { components, paths } from '../../api/schema'
import { invalidate, resource } from '../../api/store'

/*
 * Gestion › Serveur › Erreurs récentes, and the window that asks about an
 * important error (ADR 0053, lot 0): what they read, and the few choices
 * they make from it, kept apart so they can be tested.
 */

export type ErrorReport = components['schemas']['ErrorReport']
export type RecentErrors = paths['/api/v1/admin/errors']['get']['responses']['200']['content']['application/json']
export type ErrorGroup = RecentErrors['groups'][number]
export type PendingReports = paths['/api/v1/admin/error-reports']['get']['responses']['200']['content']['application/json']
export type PendingReport = PendingReports['pending'][number]
export type ReportMode = PendingReports['mode']

/** The latest warnings and errors of the logs, grouped (read again every 30 s while shown). */
export const recentErrorsResource = resource<[reference: string], RecentErrors>({
  name: 'recent-errors',
  // A reference ('' for all): the lines of the request a person saw fail.
  fetch: ([ref], signal) =>
    api<RecentErrors>(ref ? `/api/v1/admin/errors?correlation_id=${encodeURIComponent(ref)}` : '/api/v1/admin/errors', { signal }), // i18n-ignore: API path
  fresh: 15_000,
  poll: 30_000,
  events: { 'error_report.pending': 'signal' },
})

/** The important errors waiting for an answer, and the admin's choice; error_report.pending says to read again. */
export const pendingReportsResource = resource<[], PendingReports>({
  name: 'error-reports-pending',
  fetch: (_, signal) => api<PendingReports>('/api/v1/admin/error-reports', { signal }), // i18n-ignore: API path
  fresh: 60_000,
  events: { 'error_report.pending': 'signal' },
})

export type LoggingState = components['schemas']['LoggingState']

/** The journal's level: now, the configuration's, and until when a change holds. */
export const loggingResource = resource<[], LoggingState>({
  name: 'logging-level',
  fetch: (_, signal) => api<LoggingState>('/api/v1/admin/logging', { signal }), // i18n-ignore: API path
  fresh: 30_000,
})

export const loggingApi = {
  /** A level for a while (60 min by default); the configuration's level ends the change. */
  set: (level: string, minutes = 60) =>
    api<LoggingState>('/api/v1/admin/logging', { method: 'PUT', body: { level, minutes } }).finally(() => invalidate(loggingResource)), // i18n-ignore: API path
}

export type DiagnosticBundle = components['schemas']['DiagnosticBundle']

/** The diagnostic bundle (ADR 0053): what describes the server, reduced like a report. */
export const diagnosticApi = {
  get: () => api<DiagnosticBundle>('/api/v1/admin/diagnostic'), // i18n-ignore: API path
}

/** The bundle as the text copied or downloaded: indented JSON. */
export function diagnosticText(b: DiagnosticBundle): string {
  return JSON.stringify(b, null, 2) + '\n'
}

/** The file name a download gets: protoflix-diagnostic-20261211-1405.json. */
export function diagnosticName(b: DiagnosticBundle): string {
  const d = new Date(b.made)
  const p = (n: number) => String(n).padStart(2, '0')
  const stamp = Number.isNaN(d.getTime())
    ? 'now'
    : `${d.getUTCFullYear()}${p(d.getUTCMonth() + 1)}${p(d.getUTCDate())}-${p(d.getUTCHours())}${p(d.getUTCMinutes())}`
  return `protoflix-diagnostic-${stamp}.json` // i18n-ignore: file name
}

export const errorReportsApi = {
  report: (group: string) => api<ErrorReport>(`/api/v1/admin/errors/${encodeURIComponent(group)}/report`), // i18n-ignore: API path
  answer: (ids: string[], decision: 'copied' | 'declined') =>
    api<void>('/api/v1/admin/error-reports/answers', { method: 'POST', body: { group_ids: ids, decision } }).finally(() => // i18n-ignore: API path
      invalidate(pendingReportsResource),
    ),
  /** Sends these reports to the project now (only when the server can: sending === 'send'). */
  send: (ids: string[]) =>
    api<{ sent: number }>('/api/v1/admin/error-reports/send', { method: 'POST', body: { group_ids: ids } }).finally(() => // i18n-ignore: API path
      invalidate(pendingReportsResource),
    ),
  setMode: (mode: 'ask' | 'never' | 'auto') => errorReportsApi.settings({ mode }),
  /** The admin's switch, in the server's settings: send reports to the project, or only copy them. */
  setSending: (sending: boolean) => errorReportsApi.settings({ sending }),
  settings: (body: { mode?: 'ask' | 'never' | 'auto'; sending?: boolean }) =>
    api<{ mode: string; sending_enabled: boolean; reception: string }>('/api/v1/admin/error-reports/settings', { method: 'PUT', body }).finally(() => // i18n-ignore: API path
      invalidate(pendingReportsResource),
    ),
  clear: () => api<void>('/api/v1/admin/errors', { method: 'DELETE' }).finally(() => { // i18n-ignore: API path
    invalidate(recentErrorsResource)
    invalidate(pendingReportsResource)
  }),
}

/**
 * The text the admin copies: the reports exactly as the server built them,
 * indented. One report alone, or a list. Nothing is added on the way: what
 * the window shows is what is copied.
 */
export function reportText(reports: ErrorReport[]): string {
  return JSON.stringify(reports.length === 1 ? reports[0] : reports, null, 2)
}

const LATER_KEY = 'protoflix.errorReports.later' // i18n-ignore: storage key
/** « Plus tard » holds a day, on this device: the window does not come back at each page. */
export const LATER_FOR = 24 * 60 * 60 * 1000

/** The errors put off and not yet due again, on this device. */
export function putOffNow(now = Date.now()): Set<string> {
  try {
    const all = JSON.parse(localStorage.getItem(LATER_KEY) ?? '{}') as Record<string, number>
    return new Set(Object.entries(all).filter(([, until]) => until > now).map(([id]) => id))
  } catch {
    return new Set()
  }
}

/** Puts these errors off for a day (forgets those whose day is over). */
export function putOff(ids: string[], now = Date.now()) {
  try {
    const all = JSON.parse(localStorage.getItem(LATER_KEY) ?? '{}') as Record<string, number>
    const kept = Object.fromEntries(Object.entries(all).filter(([, until]) => until > now))
    for (const id of ids) kept[id] = now + LATER_FOR
    localStorage.setItem(LATER_KEY, JSON.stringify(kept))
  } catch {
    /* private browsing: put off for this page only */
  }
}

/** The errors the window asks about: those not put off ("Plus tard"). */
export function toAsk(p: PendingReports | undefined, later: ReadonlySet<string>): PendingReport[] {
  if (!p || p.mode !== 'ask') return []
  return p.pending.filter((r) => !later.has(r.id))
}

/**
 * Copies text; resolves false when the browser refuses. Without the
 * clipboard API (plain HTTP on a home network, a denied permission), a
 * selected text area and the older copy command often still work.
 */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    const area = document.createElement('textarea')
    area.value = text
    area.setAttribute('readonly', '')
    area.style.position = 'fixed'
    area.style.opacity = '0'
    document.body.append(area)
    area.select()
    try {
      return document.execCommand('copy')
    } catch {
      return false
    } finally {
      area.remove()
    }
  }
}
