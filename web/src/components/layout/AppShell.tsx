import { Navigate, Outlet, useLocation } from 'react-router-dom'
import { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { useSession } from '../../lib/household'
import { useServerSession } from '../../lib/serverSession'
import { PlayerContext, usePlayerState } from '../../lib/player'
import { RailContext } from '../../lib/rail'
import { useRemoteSignal } from '../../lib/remoteSignal'
import { Toaster } from '../../design/primitives/Toaster'
import { SideNav } from './SideNav'
import { TopBar } from './TopBar'
import { t } from '../../i18n'
import styles from './AppShell.module.css'

// The music bar shows once something plays: out of the first load too.
const MiniPlayer = lazy(() => import('./MiniPlayer').then((m) => ({ default: m.MiniPlayer })))

// Shown to admins only (the unlock, the error reports): out of everyone's first load.
const AdminUnlock = lazy(() => import('../../features/admin/AdminUnlock').then((m) => ({ default: m.AdminUnlock })))
const ErrorReportPrompt = lazy(() => import('../../features/admin/ErrorReportPrompt').then((m) => ({ default: m.ErrorReportPrompt })))
const UpdatePrompt = lazy(() => import('../../features/admin/UpdatePrompt').then((m) => ({ default: m.UpdatePrompt })))

// Only while a TV is driven from here.
const RemoteBar = lazy(() => import('../../features/remote/RemoteBar').then((m) => ({ default: m.RemoteBar })))

export function AppShell() {
  const { pathname } = useLocation()
  const admin = pathname.startsWith('/admin')
  const [open, setOpen] = useState(false)
  // The rail only unfolds in the management console.
  const rail = useMemo(() => ({ expanded: admin && open, setExpanded: setOpen }), [admin, open])
  const player = usePlayerState()
  const { driving } = useRemoteSignal()
  const demoSignedIn = useSession().id !== null
  const server = useServerSession()
  // A server decides who is signed in; without one, the demo session of this browser does.
  const signedIn = server.state === 'signed_in' || (server.state === 'absent' && demoSignedIn)

  useEffect(() => {
    window.scrollTo({ top: 0 })
  }, [pathname])

  // Not known yet: decide nothing (no flash of the login screen).
  if (server.state === 'checking') return null
  // Signed out: everything goes through the login screen.
  // A TV's link comes back here after signing in: its code would otherwise be lost on the way.
  if (!signedIn) return <Navigate to="/connexion" replace state={pathname === '/appareil' ? { from: pathname + window.location.search } : undefined} />
  // The management console is for admins only.
  if (admin && server.state === 'signed_in' && server.me.role !== 'admin') return <Navigate to="/" replace />
  // An admin opened by quick code: every admin call is refused until the password is given again.
  const locked = admin && server.state === 'signed_in' && !!server.me.admin_password_required

  return (
    <RailContext.Provider value={rail}>
      <PlayerContext.Provider value={player}>
        <div className={styles.shell} data-player={player.album ? '' : undefined} data-remote={driving ? '' : undefined}>
          <a href="#main" className={styles.skip}>
            {t.shell.skipToContent}
          </a>
          <TopBar />
          <SideNav />
          <main id="main" className={styles.main}>
            {locked && server.state === 'signed_in' ? (
              <Suspense fallback={null}>
                <AdminUnlock name={server.me.display_name} />
              </Suspense>
            ) : <Outlet />}
          </main>
          {driving && (
            <Suspense fallback={null}>
              <RemoteBar />
            </Suspense>
          )}
          {player.album && (
            <Suspense fallback={null}>
              <MiniPlayer />
            </Suspense>
          )}
          {/* An important error asks its admin whether to hand the report over (ADR 0053). */}
          {server.state === 'signed_in' && server.me.role === 'admin' && !server.me.admin_password_required && (
            <Suspense fallback={null}>
              <ErrorReportPrompt enabled />
              {/* A new version of the server is offered on arrival, as the apps do (ADR 0027, 0063). */}
              <UpdatePrompt />
            </Suspense>
          )}
          <Toaster />
        </div>
      </PlayerContext.Provider>
    </RailContext.Provider>
  )
}
