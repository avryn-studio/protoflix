import { BookOpen, Activity, Bell, Blocks, Users, Clapperboard, FolderTree, Hand, House, LayoutDashboard, ListChecks, Music, Radio, Search, Server, Settings, Tv, TvMinimalPlay, ArrowDownToLine, FolderLock, ScanSearch } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { NavLink, useLocation } from 'react-router-dom'
import { useAdminSignals } from '../../lib/adminSignals'
import type { AdminSignals } from '../../lib/adminSignals'
import { useActiveModules, useTvAllowed } from '../../lib/catalog'
import { useResourceIf } from '../../api/store'
import { isUnread, notificationsResource, useRead } from '../../api/resources/notifications'
import { musicCountResource } from '../../lib/music'
import { bookCountResource } from '../../lib/books'
import { useOnServer } from '../../lib/library'
import { useCurrentMember } from '../../lib/household'
import { useRail } from '../../lib/rail'
import { useRemoteSignal } from '../../lib/remoteSignal'
import { t } from '../../i18n'
import { health, jobs, libraries, notifications, sessions } from '../../data/mock'
import type { Notification } from '../../data/mock'
import { RailPopover } from './RailPopover'
import { UserMenu } from './UserMenu'
import styles from './SideNav.module.css'

const ModuleEntries = lazy(() => import('./ModuleEntries').then((m) => ({ default: m.ModuleEntries })))
// Opened on demand: out of the first load. The search is fetched as soon as its button is near.
const searchBubble = () => import('./SearchBubble')
const SearchBubble = lazy(() => searchBubble().then((m) => ({ default: m.SearchBubble })))
const ServerNotifications = lazy(() => import('./ServerNotifications').then((m) => ({ default: m.ServerNotifications })))
const NotificationsPanel = lazy(() => import('./NotificationsPanel').then((m) => ({ default: m.NotificationsPanel })))

export type Item = {
  to: string
  label: string
  icon: LucideIcon
  end?: boolean
  /** A count on the icon (live sessions, failed jobs). */
  count?: number
  /** Red when the count or dot signals a problem. */
  alert?: boolean
  /** A dot without a number: something needs a look. */
  dot?: boolean
}

type Mode = 'viewer' | 'admin'

const viewer = (): Item[] => [
  { to: '/', label: t.shell.nav.home, icon: House, end: true },
  { to: '/films', label: t.shell.nav.films, icon: Clapperboard },
  { to: '/series', label: t.shell.nav.series, icon: Tv },
  { to: '/tv', label: t.shell.nav.tv, icon: Radio },
  { to: '/musique', label: t.shell.nav.music, icon: Music },
  { to: '/livres', label: t.shell.nav.books, icon: BookOpen },
  { to: '/ma-bibliotheque', label: t.shell.nav.myLibrary, icon: FolderLock },
]

/** Shown only when the module is on and the account has the right. */
const downloadsItem = (): Item => ({ to: '/telechargements', label: t.shell.nav.downloads, icon: ArrowDownToLine })

const failing = jobs.filter((j) => j.state === 'failed' || j.state === 'dead_letter').length
const sourcesDown = libraries.some((l) => l.sources.some((src) => src.state !== 'online'))
const degraded = health.dependencies.some((d) => d.state !== 'ok')

/** The same rail, re-cast as the server's management console. */
/** Signals on the icons: the server's own when signed in as admin, the demo's otherwise. */
function adminItems(live: AdminSignals | null): Item[] {
  const s = live ?? { sessions: sessions.length, failing, sourcesDown, toIdentify: 0, modulesSetup: 0, serverDown: degraded, requests: null }
  return [
    { to: '/admin', label: t.shell.nav.overview, icon: LayoutDashboard, end: true },
    { to: '/admin/sessions', label: t.shell.nav.sessions, icon: Activity, count: s.sessions || undefined },
    { to: '/admin/bibliotheques', label: t.shell.nav.libraries, icon: FolderTree, dot: s.sourcesDown },
    { to: '/admin/identifier', label: t.shell.nav.identify, icon: ScanSearch, count: s.toIdentify || undefined },
    ...(s.requests === null ? [] : [{ to: '/admin/demandes', label: t.shell.nav.requests, icon: Hand, count: s.requests || undefined }]),
    { to: '/admin/taches', label: t.shell.nav.jobs, icon: ListChecks, count: s.failing || undefined, alert: s.failing > 0 },
    { to: '/admin/utilisateurs', label: t.shell.nav.users, icon: Users },
    { to: '/admin/serveur', label: t.shell.nav.server, icon: Server, dot: s.serverDown },
    { to: '/admin/modules', label: t.shell.nav.modules, icon: Blocks, dot: s.modulesSetup > 0 },
  ]
}

/**
 * The hover capsule: the icon's circle stretches to the right and reveals
 * the label, with an optional detail (a shortcut, a count, a role).
 */
function Tip({ children, extra }: { children: string; extra?: ReactNode }) {
  return (
    <span className={styles.tip} aria-hidden="true">
      <span className={styles.tipLabel}>
        <span className={styles.tipDot} />
        {children}
        {extra}
      </span>
    </span>
  )
}

export function NavItem({ item, order = 0 }: { item: Item; order?: number }) {
  const Icon = item.icon
  const label = item.count ? `${item.label} (${item.count})` : item.label
  return (
    <NavLink
      to={item.to}
      end={item.end}
      viewTransition
      aria-label={label}
      className={({ isActive }) => `${styles.item} ${isActive ? styles.active : ''}`}
      style={{ '--i': order } as CSSProperties}
    >
      <Icon size={22} strokeWidth={1.7} aria-hidden="true" />
      <span className={styles.railLabel} aria-hidden="true">
        {item.label}
      </span>
      {item.count !== undefined && (
        <span className={styles.railCount} data-alert={item.alert || undefined} aria-hidden="true">
          {item.count}
        </span>
      )}
      {item.dot && <span className={styles.railDot} aria-hidden="true" />}
      <Tip
        extra={
          item.count !== undefined ? (
            <span className={item.alert ? styles.tipCount : styles.tipMuted}>{item.count}</span>
          ) : item.dot ? (
            <span className={styles.tipMuted}>{t.shell.rail.toCheck}</span>
          ) : undefined
        }
      >
        {item.label}
      </Tip>
    </NavLink>
  )
}

/** The brand mark as a way home from the management console. */
function BrandMark() {
  return (
    <svg viewBox="0 0 32 32" width="20" height="20" aria-hidden="true">
      <path
        d="M7 4.5c0-1.6 1.7-2.5 3-1.7l17 10.6c1.3.8 1.3 2.6 0 3.4L10 27.4c-1.3.8-3-.1-3-1.7z"
        fill="currentColor"
      />
    </svg>
  )
}

function HomeLink() {
  return (
    <NavLink to="/" viewTransition aria-label={t.shell.rail.backToApp} className={`${styles.item} ${styles.home}`}>
      <BrandMark />
      <span className={styles.railLabel} aria-hidden="true">
        {t.shell.rail.backToApp}
      </span>
      <Tip extra={<span className={styles.tipMuted}>{t.shell.nav.home}</span>}>{t.shell.rail.backToApp}</Tip>
    </NavLink>
  )
}

/** Search sits at the top of the rail and pops a bubble out to its right. */
function RailSearch({ mode }: { mode: Mode }) {
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const { pathname } = useLocation()
  // Remember the page it was opened on: navigating elsewhere closes it.
  const [openOn, setOpenOn] = useState<string | null>(null)
  const open = openOn === pathname
  const [closing, setClosing] = useState(false)
  const closeTimer = useRef(0)
  const setOpen = useCallback(
    (v: boolean) => {
      window.clearTimeout(closeTimer.current)
      if (v) {
        setClosing(false)
        setOpenOn(pathname)
      } else if (openOn === pathname) {
        // Play the fold-away first; the bubble unmounts when it finishes,
        // with a timed fallback in case animationend never fires (hidden tab).
        setClosing(true)
        closeTimer.current = window.setTimeout(() => {
          setClosing(false)
          setOpenOn((o) => (o === pathname ? null : o))
        }, 260)
      }
    },
    [pathname, openOn],
  )
  const finishClose = useCallback(() => {
    window.clearTimeout(closeTimer.current)
    setClosing(false)
    setOpenOn(null)
  }, [])

  // "/" opens search from anywhere, as in most media apps.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const typing = e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement
      if (e.key === '/' && !typing) {
        e.preventDefault()
        setOpen(true)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [setOpen])

  // Close on any press outside the bubble.
  useEffect(() => {
    if (!open) return
    const onDown = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onDown)
    return () => document.removeEventListener('pointerdown', onDown)
  }, [open, setOpen])

  return (
    <div ref={root} className={styles.search} data-open={open || undefined}>
      <button
        ref={button}
        className={styles.item}
        aria-label={t.shell.rail.search}
        aria-expanded={open}
        aria-haspopup="dialog"
        onPointerEnter={() => void searchBubble()}
        onFocus={() => void searchBubble()}
        onClick={() => setOpen(!open || closing)}
      >
        <Search size={22} strokeWidth={1.7} aria-hidden="true" />
        <span className={styles.railLabel} aria-hidden="true">
          {t.common.search} <kbd className={styles.tipKbd}>/</kbd>
        </span>
        <Tip extra={<kbd className={styles.tipKbd}>/</kbd>}>{mode === 'admin' ? t.shell.rail.searchAdmin : t.common.search}</Tip>
      </button>
      {open && (
        <Suspense fallback={null}>
          <SearchBubble mode={mode} closing={closing} onClose={(how) => {
              if (how === 'escape') button.current?.focus()
              setOpen(false)
            }}
            onClosed={finishClose} />
        </Suspense>
      )}
    </div>
  )
}

export function SideNav() {
  const onServer = useOnServer()
  const me = useCurrentMember()
  const [demoItems, setItems] = useState<Notification[]>(notifications)
  const { pathname } = useLocation()
  const mode: Mode = pathname.startsWith('/admin') ? 'admin' : 'viewer'
  const active = useActiveModules()
  // The requests' news lead to their pages: silent while the module is off (ADR 0071).
  // i18n-ignore: module id
  const told = (useResourceIf(onServer, notificationsResource).data ?? []).filter((n) => active.has('requests') || !/^(request\.|title\.arrived$)/.test(n.kind))
  const read = useRead()
  const unread = onServer ? told.filter((n) => isUnread(n, read)).length : demoItems.filter((n) => n.unread).length
  const tv = useTvAllowed()
  // On a server, music shows once there is some for this account.
  const music = (useResourceIf(onServer, musicCountResource).data ?? 0) > 0
  // Books too (ADR 0073); the demo has none.
  const books = (useResourceIf(onServer, bookCountResource).data ?? 0) > 0
  // Optional sections appear only while their module runs (ADR 0022).
  // i18n-ignore: module ids, not text
  const watching = viewer().filter((i) => (i.to !== '/tv' || tv) && (i.to !== '/musique' || !onServer || music) && (i.to !== '/livres' || books))
  // A TV within reach: to drive what plays there, even when it was not sent from here.
  const { reachable } = useRemoteSignal()
  const signals = useAdminSignals(mode === 'admin')
  const entries = mode === 'admin' ? adminItems(signals) : active.has('downloads') && me.downloads ? [...watching, downloadsItem()] : watching
  const { expanded, setExpanded } = useRail()
  const nav = useRef<HTMLElement>(null)

  // The unfolded rail closes on Escape and on a press outside it (or its toggle).
  useEffect(() => {
    if (!expanded) return
    const onDown = (e: PointerEvent) => {
      const t = e.target as Element
      if (!nav.current?.contains(t) && !t.closest('[data-rail-toggle]')) setExpanded(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setExpanded(false)
    }
    document.addEventListener('pointerdown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [expanded, setExpanded])

  return (
    <nav
      ref={nav}
      data-expanded={expanded || undefined}
      className={styles.nav}
      aria-label={mode === 'admin' ? t.shell.nav.admin : t.shell.rail.main}
      data-mode={mode}
    >
      {/* A band of light runs down the rail each time it changes role. */}
      <span key={`sweep-${mode}`} className={styles.sweep} aria-hidden="true" />

      <div className={styles.group}>
        <RailSearch mode={mode} />
        <span className={styles.rule} aria-hidden="true" />
        {/* Keyed by mode: the new set of entries cascades in. */}
        <div key={mode} className={styles.entries}>
          {entries.map((item, i) => (
            <NavItem key={item.to} item={item} order={i} />
          ))}
          {/* The modules' pages (ADR 0030): their own chunk, after the first paint. */}
          {mode === 'viewer' && (
            <Suspense fallback={null}>
              <ModuleEntries from={entries.length} />
            </Suspense>
          )}
        </div>
      </div>

      <div className={styles.group}>
        {reachable && mode === 'viewer' && (
          <button className={styles.item} aria-label={t.shell.rail.driveTv} aria-haspopup="dialog" onClick={() => void import('../../lib/remote').then((m) => m.openPicker(null))}>
            <TvMinimalPlay size={22} strokeWidth={1.7} aria-hidden="true" />
            <span className={styles.railLabel} aria-hidden="true">
              {t.shell.rail.driveTv}
            </span>
            <Tip>{t.shell.rail.driveTv}</Tip>
          </button>
        )}
        <RailPopover
          label={unread ? t.shell.rail.notificationsUnread(unread) : t.shell.rail.notifications}
          dialogLabel={t.shell.rail.notifications}
          anchor="bottom"
          width={400}
          triggerClassName={`${styles.item} ${styles.bell}`}
          trigger={
            <>
              <Bell size={22} strokeWidth={1.7} aria-hidden="true" />
              <span className={styles.railLabel} aria-hidden="true">
                {t.shell.rail.notifications}
              </span>
              {unread > 0 && <span className={styles.badge} aria-hidden="true" />}
            </>
          }
          tip={<Tip extra={unread > 0 ? <span className={styles.tipCount}>{unread}</span> : undefined}>{t.shell.rail.notifications}</Tip>}
        >
          {(close) => (
            <Suspense fallback={null}>
              {onServer ? (
                <ServerNotifications list={told} close={close} />
              ) : (
                <NotificationsPanel
                  items={demoItems}
                  close={close}
                  onRead={(id) => setItems((list) => list.map((n) => (n.id === id ? { ...n, unread: false } : n)))}
                  onReadAll={() => setItems((list) => list.map((n) => ({ ...n, unread: false })))}
                />
              )}
            </Suspense>
          )}
        </RailPopover>
        {mode === 'admin' ? (
          <HomeLink key="home" />
        ) : (
          <NavItem key="admin" item={{ to: '/admin', label: t.shell.nav.admin, icon: Settings }} />
        )}
        <RailPopover
          label={t.shell.rail.profileOf(me.name)}
          dialogLabel={t.shell.rail.profileMenu}
          anchor="bottom"
          width={340}
          triggerClassName={`${styles.item} ${styles.profile}`}
          trigger={
            <>
              <span className={styles.avatar} style={{ '--hue': me.hue } as CSSProperties} aria-hidden="true">
                {me.name.trim()[0] ?? '?'}
              </span>
              <span className={styles.railLabel} aria-hidden="true">
                {me.name}
              </span>
            </>
          }
          tip={<Tip extra={<span className={styles.tipMuted}>{t.shell.rail.profile}</span>}>{me.name}</Tip>}
        >
          {(close) => <UserMenu close={close} />}
        </RailPopover>
      </div>
    </nav>
  )
}
