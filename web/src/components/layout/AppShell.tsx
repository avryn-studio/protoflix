import { Navigate, Outlet, useLocation } from 'react-router-dom'
import { useEffect, useMemo, useState } from 'react'
import { useSession } from '../../lib/household'
import { useServerSession } from '../../lib/serverSession'
import { PlayerContext, usePlayerState } from '../../lib/player'
import { RailContext } from '../../lib/rail'
import { MiniPlayer } from './MiniPlayer'
import { Toaster } from '../../design/primitives/Toaster'
import { SideNav } from './SideNav'
import { TopBar } from './TopBar'
import { t } from '../../i18n'
import { AdminUnlock } from '../../features/admin/AdminUnlock'
import { ErrorReportPrompt } from '../../features/admin/ErrorReportPrompt'
import styles from './AppShell.module.css'

export function AppShell() {
  const { pathname } = useLocation()
  const admin = pathname.startsWith('/admin')
  const [open, setOpen] = useState(false)
  // The rail only unfolds in the management console.
  const rail = useMemo(() => ({ expanded: admin && open, setExpanded: setOpen }), [admin, open])
  const player = usePlayerState()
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
        <div className={styles.shell} data-player={player.album ? '' : undefined}>
          <a href="#main" className={styles.skip}>
            {t.shell.skipToContent}
          </a>
          <TopBar />
          <SideNav />
          <main id="main" className={styles.main}>
            {locked && server.state === 'signed_in' ? <AdminUnlock name={server.me.display_name} /> : <Outlet />}
          </main>
          <MiniPlayer />
          {/* An important error asks its admin whether to hand the report over (ADR 0053). */}
          <ErrorReportPrompt enabled={server.state === 'signed_in' && server.me.role === 'admin' && !server.me.admin_password_required} />
          <Toaster />
        </div>
      </PlayerContext.Provider>
    </RailContext.Provider>
  )
}
