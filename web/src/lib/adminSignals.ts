import { adminModulesResource, jobsResource, librariesResource, serverReportResource } from '../api/resources/admin'
import { useResourceIf } from '../api/store'
import { adminSessionsResource } from './adminSessions'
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
  if (!live) return null
  const r = report.data as Report | undefined
  return {
    sessions: sessions.data?.length ?? 0,
    failing: (jobs.data ?? []).filter((j) => j.state === 'failed' || j.state === 'dead_letter').length,
    sourcesDown: (libs.data ?? []).some((l) => (l.admin?.sources ?? []).some((s) => s.state !== 'online')),
    toIdentify: (libs.data ?? []).reduce((n, l) => n + (l.admin?.pending_matches ?? 0), 0),
    // Only a module in error: one waiting for optional settings is not a problem to flag.
    modulesSetup: (mods.data ?? []).filter((m) => m.state === 'error').length,
    serverDown: report.status === 'error' || r?.database?.state === 'down' || r?.engine?.state === 'broken',
  }
}
