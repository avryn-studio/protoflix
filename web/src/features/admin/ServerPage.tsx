import { ChevronLeft } from 'lucide-react'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import type { ComponentType } from 'react'
import { Link, Navigate, useLocation, useParams } from 'react-router-dom'
import { Skeleton } from '../../design/primitives/Skeleton'
import { t } from '../../i18n'
import { useServerSession } from '../../lib/serverSession'
import { pageTitle } from '../../lib/title'
import { AreaMenu } from './server/AreaMenu'
import { ServerMap } from './server/ServerMap'
import { routeOf, sectionOf, SERVER_ROUTE } from './server/sections'
import type { SectionId } from './server/sections'
import styles from './server/ServerArea.module.css'
import { useArea } from './server/useArea'
import { UPDATES_ANCHOR } from './updates'

/*
 * Gestion › Serveur: the map of the server (what runs in it, what it is tied
 * to, how each part is doing), then one page per section beside a menu that
 * keeps them all at hand. Each section, and each link, has its own address.
 */

const DemoServerPage = lazy(() => import('./DemoServerPage').then((m) => ({ default: m.DemoServerPage })))

type Page = ComponentType<{ rest: string }>

const loaders: Record<SectionId, () => Promise<Page>> = {
  general: () => import('./server/GeneralPage').then((m) => m.GeneralPage),
  playback: () => import('./server/PlaybackPage').then((m) => m.PlaybackPage),
  conversion: () => import('./server/ConversionPage').then((m) => m.ConversionPage),
  storage: () => import('./server/StoragePage').then((m) => m.StoragePage),
  guardian: () => import('./GuardianPage').then((m) => m.GuardianPage),
  quality: () => import('../quality/QualityPage').then((m) => m.QualityPage),
  updates: () => import('./server/UpdatesPage').then((m) => m.UpdatesPage),
  errors: () => import('./ErrorsPage').then((m) => m.ErrorsPage),
  links: () => import('./links/LinksPage').then((m) => m.LinksPage),
  backup: () => import('./BackupPage').then((m) => m.BackupPage),
  notifications: () => import('./NotificationDestinationsPage').then((m) => m.NotificationDestinationsPage),
  workers: () => import('./WorkersPage').then((m) => m.WorkersPage),
}

/** Fetched ahead: a section already there opens in place, without a flash of its placeholder. */
const ready: Partial<Record<SectionId, Page>> = {}
const load = (id: SectionId) => loaders[id]().then((page) => (ready[id] = page))
const pages = Object.fromEntries((Object.keys(loaders) as SectionId[]).map((id) => [id, lazy(() => load(id).then((page) => ({ default: page })))])) as unknown as Record<SectionId, Page>

function SectionBody({ id, rest }: { id: SectionId; rest: string }) {
  // Chosen once: the page must not be mounted again when its code arrives.
  const [Body] = useState<Page>(() => ready[id] ?? pages[id])
  return <Body rest={rest} />
}

export function ServerPage() {
  const session = useServerSession()
  const live = session.state === 'signed_in' && session.me.role === 'admin'
  const splat = useParams()['*']
  const { hash } = useLocation()
  if (!live)
    return (
      <Suspense fallback={null}>
        <DemoServerPage />
      </Suspense>
    )
  // The address the updates had before they got a page.
  if (!splat && hash === `#${UPDATES_ANCHOR}`) return <Navigate to={routeOf('updates')} replace />
  return <LiveArea splat={splat} />
}

function LiveArea({ splat }: { splat?: string }) {
  const at = sectionOf(splat)
  const area = useArea()
  const ta = t.server.area
  const id = at?.id ?? null

  // The tab's title: the route sets the server page's as it mounts, the section's comes after it.
  const title = t.shell.nav.adminPage(id ? ta.sections[id].title : t.shell.nav.server)
  useEffect(() => {
    const later = setTimeout(() => (document.title = pageTitle(title)))
    return () => clearTimeout(later)
  }, [title])

  // The other sections' code comes while nothing else happens: opening one is then immediate.
  useEffect(() => {
    const all = () => (Object.keys(loaders) as SectionId[]).forEach((s) => void load(s).catch(() => undefined))
    if (typeof requestIdleCallback !== 'function') {
      const later = setTimeout(all, 1500)
      return () => clearTimeout(later)
    }
    const idle = requestIdleCallback(all, { timeout: 4000 })
    return () => cancelIdleCallback(idle)
  }, [])

  // The keyboard follows: into the section opened from the map, back to its place on it afterwards.
  const content = useRef<HTMLDivElement>(null)
  const before = useRef(id)
  const [from, setFrom] = useState<SectionId | null>(null)
  if (id && from !== id) setFrom(id)
  useEffect(() => {
    const was = before.current
    before.current = id
    if (was === null && id) content.current?.focus({ preventScroll: true })
  }, [id])

  if (!at) return <ServerMap area={area} from={from} />
  return (
    <div className={styles.area}>
      <AreaMenu id={at.id} area={area} />
      <div className={styles.content} ref={content} tabIndex={-1} role="region" aria-label={ta.sections[at.id].title}>
        <Link to={SERVER_ROUTE} viewTransition className={styles.back}>
          <ChevronLeft size={18} aria-hidden="true" />
          {ta.back}
        </Link>
        <Suspense
          key={at.id}
          fallback={
            <div className={styles.waiting}>
              <Skeleton width={260} height={34} />
              <Skeleton shape="card" height={180} />
            </div>
          }
        >
          <SectionBody id={at.id} rest={at.rest} />
        </Suspense>
      </div>
    </div>
  )
}
