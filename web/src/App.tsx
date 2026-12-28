import { lazy, Suspense } from 'react'
import { createBrowserRouter, Navigate, Outlet, RouterProvider, useLocation } from 'react-router-dom'
import { useRouteTitle } from './lib/title'
import { AppShell } from './components/layout/AppShell'
import { HomePage } from './features/home/HomePage'
import { ErrorPage } from './features/misc/ErrorPage'
import { Unreachable } from './features/misc/Unreachable'
import { DEMO, OPEN } from './lib/demo'
import { OpenDemoBar } from './components/layout/OpenDemoBar'
import { setRoutePattern } from './lib/clientErrors'
import { sessionEndedAt, useServerSession } from './lib/serverSession'
import { loadBooksText, loadConsoleText, loadMyLibraryText, t } from './i18n'

// The TVs of the house (ADR 0044): after the first page, not before it.
const RemoteRoot = lazy(() => import('./features/remote/RemoteRoot').then((m) => ({ default: m.RemoteRoot })))

/** Every page: the tab's title follows the route (lib/title.ts). */
function Root() {
  useRouteTitle()
  const session = useServerSession()
  // Without the demo, no server means nothing to show: said so, instead of synthetic data.
  const { pathname } = useLocation()
  if (!DEMO && session.state === 'absent') return <Unreachable />
  // The session ended during use, on a page outside the shell (the player): to the sign-in screen too.
  if (session.state === 'signed_out' && sessionEndedAt() && !/^\/(connexion|invitation)/.test(pathname)) return <Navigate to="/connexion" replace />
  return (
    <>
      <Outlet />
      {session.state === 'signed_in' && (
        <Suspense fallback={null}>
          <RemoteRoot />
        </Suspense>
      )}
      {OPEN && <OpenDemoBar />}
    </>
  )
}

/*
 * The home ships in the main bundle: it is where everyone lands. Every
 * other page is its own chunk, fetched on first visit. The router waits
 * for it before switching, so the view transition still plays and no
 * blank page shows in between.
 */
const router = createBrowserRouter([
  {
    element: <Root />,
    errorElement: <ErrorPage />,
    children: [
      // Full-screen pages: no rail, no shell.
      { handle: { title: () => t.shell.nav.login }, path: 'connexion', errorElement: <ErrorPage />, lazy: () => import('./features/auth/LoginPage').then((m) => ({ Component: m.LoginPage })) },
      { handle: { title: () => t.shell.nav.invite }, path: 'invitation/:code', errorElement: <ErrorPage />, lazy: () => import('./features/auth/InvitePage').then((m) => ({ Component: m.InvitePage })) },
      { handle: { title: () => t.auth.reset.pageTitle }, path: 'mot-de-passe', errorElement: <ErrorPage />, lazy: () => import('./features/auth/PasswordResetPage').then((m) => ({ Component: m.PasswordResetPage })) },
      { path: 'profils', element: <Navigate to="/connexion" replace /> },
      // A book's text comes with its pages (loadBooksText), as the console's does.
      { path: 'livres/:id/lire', errorElement: <ErrorPage />, lazy: () => Promise.all([import('./features/books/BookReader'), loadBooksText()]).then(([m]) => ({ Component: m.BookReader })) },
      { path: 'lecture/:id', errorElement: <ErrorPage />, lazy: () => import('./features/player/PlayerPage').then((m) => ({ Component: m.PlayerPage })) },
      {
        element: <AppShell />,
        errorElement: <ErrorPage />,
        children: [
          {
            // A page that breaks shows its error inside the shell: the rail stays, the way out too.
            errorElement: <ErrorPage />,
            children: [
              { index: true, element: <HomePage />, handle: { title: () => t.shell.nav.home } },
              {
                handle: { title: () => t.shell.nav.films },
                path: 'films',
                lazy: () => import('./features/browse/BrowsePage').then(({ BrowsePage }) => ({ element: <BrowsePage kind="films" /> })),
              },
              {
                handle: { title: () => t.shell.nav.series },
                path: 'series',
                lazy: () => import('./features/browse/BrowsePage').then(({ BrowsePage }) => ({ element: <BrowsePage kind="series" /> })),
              },
              { handle: { title: () => t.shell.nav.search }, path: 'recherche', lazy: () => import('./features/search/SearchPage').then((m) => ({ Component: m.SearchPage })) },
              { path: 'titre/:id', lazy: () => import('./features/title/TitlePage').then((m) => ({ Component: m.TitlePage })) },
              { path: 'personne/:id', lazy: () => import('./features/credits/CreditsPages').then((m) => ({ Component: m.PersonPage })) },
              { path: 'saga/:id', lazy: () => import('./features/credits/CreditsPages').then((m) => ({ Component: m.SagaPage })) },
              { handle: { title: () => t.shell.nav.tv }, path: 'tv', lazy: () => import('./features/tv/TvPage').then((m) => ({ Component: m.TvPage })) },
              { handle: { title: () => t.shell.nav.music }, path: 'musique', lazy: () => import('./features/music/MusicPage').then((m) => ({ Component: m.MusicPage })) },
              { path: 'm/:module/:surface', lazy: () => import('./features/surfaces/SurfacePage').then((m) => ({ Component: m.SurfacePage })) },
              { path: 'musique/album/:id', lazy: () => import('./features/music/AlbumPage').then((m) => ({ Component: m.AlbumPage })) },
              { path: 'musique/playlist/:id', lazy: () => import('./features/music/PlaylistPage').then((m) => ({ Component: m.PlaylistPage })) },
              { path: 'musique/youtube/:id', lazy: () => import('./features/music/youtube/YouTubePage').then((m) => ({ Component: m.YouTubePage })) },
              { handle: { title: () => t.shell.nav.books }, path: 'livres', lazy: () => Promise.all([import('./features/books/BooksPage'), loadBooksText()]).then(([m]) => ({ Component: m.BooksPage })) },
              { path: 'livres/:id', lazy: () => Promise.all([import('./features/books/BookPage'), loadBooksText()]).then(([m]) => ({ Component: m.BookPage })) },
              { handle: { title: () => t.shell.nav.myLibrary }, path: 'ma-bibliotheque', lazy: () => Promise.all([import('./features/mylibrary/MyLibraryPage'), loadMyLibraryText()]).then(([m]) => ({ Component: m.MyLibraryPage })) },
              { handle: { title: () => t.shell.nav.downloads }, path: 'telechargements', lazy: () => import('./features/downloads/DownloadsPage').then((m) => ({ Component: m.DownloadsPage })) },
              { handle: { title: () => t.shell.nav.myList }, path: 'ma-liste', lazy: () => import('./features/me/ListPage').then((m) => ({ Component: m.ListPage })) },
              { handle: { title: () => t.shell.nav.requests }, path: 'demandes', lazy: () => import('./features/requests/RequestsPage').then((m) => ({ Component: m.RequestsPage })) },
              { handle: { title: () => t.shell.nav.history }, path: 'historique', lazy: () => import('./features/me/HistoryPage').then((m) => ({ Component: m.HistoryPage })) },
              { path: 'ensemble/:code?', lazy: () => import('./features/together/JoinPage').then((m) => ({ Component: m.JoinPage })) },
              { handle: { title: () => t.shell.nav.welcome }, path: 'bienvenue', lazy: () => import('./features/welcome/WelcomePage').then((m) => ({ Component: m.WelcomePage })) },
              { handle: { title: () => t.account.pair.pageTitle }, path: 'appareil', lazy: () => import('./features/me/PairPage').then((m) => ({ Component: m.PairPage })) },
              // The links between servers are set in the console: this address, long in the account menu, leads an administrator there.
              { path: 'liens', element: <Navigate to="/admin/serveur/liens" replace /> },
              { handle: { title: () => t.shell.nav.account }, path: 'compte', lazy: () => import('./features/me/AccountPage').then((m) => ({ Component: m.AccountPage })) },
              {
                path: 'admin',
                errorElement: <ErrorPage />,
                // The console's text comes with it: only administrators pay for it.
                lazy: () => Promise.all([import('./features/admin/AdminLayout'), loadConsoleText()]).then(([m]) => ({ Component: m.AdminLayout })),
                children: [
                  { index: true, handle: { title: () => t.shell.nav.adminPage(t.shell.nav.overview) }, lazy: () => import('./features/admin/DashboardPage').then((m) => ({ Component: m.DashboardPage })) },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.libraries) }, path: 'bibliotheques', lazy: () => import('./features/admin/LibrariesPage').then((m) => ({ Component: m.LibrariesPage })) },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.identify) }, path: 'identifier', lazy: () => import('./features/admin/IdentifyPage').then((m) => ({ Component: m.IdentifyPage })) },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.requests) }, path: 'demandes', lazy: () => import('./features/requests/AdminRequestsPage').then((m) => ({ Component: m.AdminRequestsPage })) },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.sessions) }, path: 'sessions', lazy: () => import('./features/admin/SessionsPage').then((m) => ({ Component: m.SessionsPage })) },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.jobs) }, path: 'taches', lazy: () => import('./features/admin/JobsPage').then((m) => ({ Component: m.JobsPage })) },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.users) }, path: 'utilisateurs', lazy: () => import('./features/admin/UsersPage').then((m) => ({ Component: m.UsersPage })) },
                  { path: 'liens', element: <Navigate to="/admin/serveur/liens" replace /> },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.server) }, path: 'serveur/*', lazy: () => import('./features/admin/ServerPage').then((m) => ({ Component: m.ServerPage })) },
                  { handle: { title: () => t.shell.nav.adminPage(t.shell.nav.modules) }, path: 'modules', lazy: () => import('./features/admin/ModulesPage').then((m) => ({ Component: m.ModulesPage })) },
                  { path: 'migration', lazy: () => import('./features/admin/MigrationPage') },
                ],
              },
              { path: '*', lazy: () => import('./features/misc/NotFoundPage').then((m) => ({ Component: m.NotFoundPage })) },
            ],
          },
        ],
      },
    ],
  },
  // The public demo lives under /essayer/ (VITE_DEMO=open): every route under that base.
], { basename: import.meta.env.BASE_URL.replace(/\/$/, '') || '/' })

// An error's screen, for the server's log: the route as declared here (titre/:id), never the address's values.
setRoutePattern(() => router.state.matches.map((m) => m.route.path ?? '').filter(Boolean).join('/'))

export default function App() {
  return <RouterProvider router={router} />
}
