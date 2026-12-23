import { adminModulesResource, jobsResource, librariesResource, serverReportResource } from '../api/resources/admin'
import { adminRequestsResource } from '../api/resources/requests'
import { useResourceIf } from '../api/store'
import { adminSessionsResource } from './adminSessions'
import { useActiveModules } from './catalog'
import { useServerSession } from './serverSession'

/*
 * The few signals the management rail shows on its icons (sessions playing,
 * failed tasks, sources offline, modules to set up, server trouble). They
 * read the same resources as the pages (api/store.ts): no request of their
 * own, and nothing at all outside the management console. null: no admin
 * session, the rail keeps its demo values.
 */

export type AdminSignals = {
  sessions: number
  failing: number
  sourcesDown: boolean
  /** Titles waiting for the admin's choice (À identifier). */
  toIdentify: number
  modulesSetup: number
  serverDown: boolean
  /** Titles asked for and not answered; null when « Demandes » is off (no page to show). */
  requests: number | null
}

type Report = { engine?: { state: string }; database?: { state: string } }

export function useAdminSignals(enabled: boolean): AdminSignals | null {
  const session = useServerSession()
  const live = enabled && session.state === 'signed_in' && session.me.role === 'admin'
  const sessions = useResourceIf(live, adminSessionsResource)
  const jobs = useResourceIf(live, jobsResource)
  const libs = useResourceIf(live, librariesResource)
  const mods = useResourceIf(live, adminModulesResource)
  const report = useResourceIf(live, serverReportResource)
  const asksOn = useActiveModules().has('requests') // i18n-ignore: module id
  const asks = useResourceIf(live && asksOn, adminRequestsResource)
  if (!live) return null
  const r = report.data as Report | undefined
  return {
    sessions: sessions.data?.length ?? 0,
    failing: (jobs.data ?? []).filter((j) => j.state === 'failed' || j.state === 'dead_letter').length,
    sourcesDown: (libs.data ?? []).some((l) => (l.admin?.sources ?? []).some((s) => s.state !== 'online')),
    toIdentify: (libs.data ?? []).reduce((n, l) => n + (l.admin?.pending_matches ?? 0), 0),
    // Only a module in error: one waiting for optional settings is not a problem to flag.
    modulesSetup: (mods.data ?? []).filter((m) => m.state === 'error').length,
    requests: asksOn ? (asks.data ?? []).filter((r) => r.state === 'pending').length : null,
    serverDown: report.status === 'error' || r?.database?.state === 'down' || r?.engine?.state === 'broken',
  }
}
