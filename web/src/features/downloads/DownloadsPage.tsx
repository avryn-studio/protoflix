import { ChevronLeft, ChevronRight, ShieldAlert } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { DragEvent } from 'react'
import { Link } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { libraries } from '../../data/mock'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'
import { buttonClass } from '../../design/primitives/buttonClass'
import { useActiveModules } from '../../lib/catalog'
import { downloadsApi, torrentSource, type DownloadSource, type TorrentFile, useDebridAccount, useDebridHosters, useServerDownloads } from '../../lib/downloads'
import { resumeDrop, stopDrop } from '../../lib/drops'
import { modules, useCurrentMember, useHousehold, useModules } from '../../lib/household'
import { useServerLibraries } from '../../lib/serverAdmin'
import { useOnServer } from '../../lib/library'
import { useResourceIf } from '../../api/store'
import { spaceResource } from '../../api/resources/downloads'
import { SearchPanel } from './SearchPanel'
import { AddForm } from './AddForm'
import type { Destination, NewDownload } from './AddForm'
import { Card, Done } from './Cards'
import type { CardAction } from './Cards'
import styles from './Downloads.module.css'
import { Header } from './Header'
import { hostsOf, quotaText } from './hosts'
import { debridHosts } from './inspect'
import type { Host } from './inspect'
import { actDemo, advanceDemo, fromServer, moving, pauseAllDemo, resumeAllDemo, seed, seedHistory } from './model'
import type { Item, State } from './model'
import { LinkCopies } from '../links/LinkCopies'

/*
 * /telechargements (lot F5): the queue of the server (useServerDownloads,
 * kept current by its events) or the demo's own, the form to add one, and
 * the cards. Each part lives in its file: Header, AddForm, Cards, model.
 */

const demoPast = seedHistory(24).concat(seedHistory(25)).slice(0, 40)

/** Finished downloads shown at a time: a short page, the rest behind the pager. */
const DONE_PER_PAGE = 12

export function DownloadsPage() {
  const me = useCurrentMember()
  const { members } = useHousehold()
  const demoMod = useModules()
  const isAdmin = me.role === 'admin'
  const server = useServerDownloads()
  const activeMods = useActiveModules()
  const serverLibs = useServerLibraries()
  const debridAcc = useDebridAccount(useOnServer() && isAdmin)
  // A server session decides the mode, not the arrival of the queue: until it comes, an empty
  // queue, never the demo's (its made-up rates would land in the curve).
  const live = useOnServer()
  const space = useResourceIf(live, spaceResource).data
  // On a server, what the page shows comes from it; the demo keeps its own switches.
  // i18n-ignore: module id
  const debridLinked = activeMods.has('debrid.megadebrid') && (!isAdmin || !!debridAcc.account?.connected)
  // i18n-ignore: module id
  const hostersList = useDebridHosters(live && activeMods.has('debrid.megadebrid'))
  // Mega-Debrid's hosts: the server's list, or the demo's sample.
  const hosts: Host[] | null = live ? hostsOf(hostersList) : debridHosts
  const quotaOf = (i: Item) => {
    const h = i.hoster ? hosts?.find((x) => x.name === i.hoster) : undefined
    return h?.quota ? quotaText(h) : undefined
  }
  const mod = live
    ? {
        downloads: activeMods.has('downloads'),
        // i18n-ignore: module ids
        torrents: activeMods.has('client.qbittorrent') || activeMods.has('client.transmission'),
        seeding: false,
        limit: 0,
        debrid: { connected: debridLinked, torrents: debridAcc.account?.route_torrents ?? debridLinked, hosters: debridAcc.account?.route_hosters ?? debridLinked },
      }
    : demoMod

  const [demoItems, setItems] = useState(seed)
  const [error, setError] = useState('')
  const form = useRef<HTMLDivElement>(null)
  const [scope, setScope] = useState<'mine' | 'all'>('mine')
  // The history, a page at a time: the latest first.
  const [donePage, setDonePage] = useState(0)
  const [dragging, setDragging] = useState(false)
  const [dropped, setDropped] = useState<{ link?: string; file?: TorrentFile; k: number } | null>(null)
  // Total rates seen on this page; the demo starts from a drawn past, a server from nothing.
  const [throughput, setThroughput] = useState<number[]>([])

  const libName = Object.fromEntries((serverLibs.libraries ?? []).map((l) => [l.id, l.name]))
  const items = live ? (server?.items ?? []).map(fromServer(server?.history ?? {}, libName)) : demoItems

  // The demo's queue moves on its own clock.
  const cap = mod.limit
  useEffect(() => {
    if (live) return
    const id = window.setInterval(() => setItems((list) => advanceDemo(list, cap)), 1200)
    return () => window.clearInterval(id)
  }, [cap, live])

  const curve = live ? throughput : [...demoPast, ...throughput].slice(-40)
  // The header curve follows the total rate.
  const total = items.reduce((t, i) => t + (moving(i.state) ? i.rateMbps : 0), 0)
  useEffect(() => {
    const id = window.setTimeout(() => setThroughput((h) => [...h.slice(-39), total]), 0)
    return () => window.clearTimeout(id)
  }, [total])

  if (!mod.downloads || (!me.downloads && !(live && isAdmin))) return (
      <>
        <Blocked off={!mod.downloads} isAdmin={isAdmin} live={live} />
        {/* Copies from linked servers are not downloads: they show even so. */}
        {live && <LinkCopies headingClass={styles.h2} />}
      </>
    )

  const open: Destination[] = (serverLibs.libraries ?? [])
    // An admin may file anywhere; other accounts only where the admin opened the door.
    .filter((l) => l.kind !== 'private' && (isAdmin || l.accepts_downloads))
    // The kind under the name, unless the name already says it (« Films » · « Films »).
    .map((l) => {
      const kind = t.downloads.page.kindHint[l.kind] ?? ''
      return { id: l.id, label: l.name, free: space?.[l.id], hint: kind.toLocaleLowerCase() === l.name.trim().toLocaleLowerCase() ? '' : kind }
    })
  const destinations: Destination[] = live
    ? // « Automatique » first, chosen by default: the server files each file itself (ADR 0036).
      open.length
      ? [{ id: 'auto', label: t.downloads.page.auto, hint: t.downloads.page.autoHint }, ...open]
      : []
    : [
        { id: 'private', label: t.downloads.page.myLibrary, hint: t.downloads.page.private },
        ...libraries.filter((l) => me.libraries.includes(l.id) && (l.kind === 'movies' || l.kind === 'series')).map((l) => ({ id: l.id, label: l.name, hint: t.downloads.page.shared })),
      ]
  const shown = items.filter((i) => scope === 'all' || i.owner === me.id)
  const active = shown.filter((i) => i.state !== 'completed')
  const done = shown.filter((i) => i.state === 'completed')
  const pages = Math.max(1, Math.ceil(done.length / DONE_PER_PAGE))
  const page = Math.min(donePage, pages - 1)
  const remainingMb = active.reduce((t, i) => t + (i.state === 'failed' ? 0 : (1 - i.progress) * i.sizeMb), 0)
  const shownRate = shown.reduce((t, i) => t + (moving(i.state) ? i.rateMbps : 0), 0)

  const run = (p: Promise<unknown>) => {
    setError('')
    return p.then(
      () => (server?.reload(), true),
      (e) => (setError(errorText(e, 'downloads')), false),
    )
  }

  const add = async (n: NewDownload): Promise<boolean> => {
    if (live) {
      if (!n.dest) {
        setError(
          isAdmin
            ? t.downloads.page.noLibraryAdmin
            : t.downloads.page.noLibraryMember,
        )
        return false
      }
      const source = async (): Promise<DownloadSource> =>
        n.file ? torrentSource(n.file) : n.kind === 'magnet' ? { kind: 'magnet', uri: n.link } : { kind: 'url', url: n.link }
      return run(source().then((s) => downloadsApi.add({ source: s, ...(n.route && { route: n.route }), ...(n.dest === 'auto' ? { destination: 'auto' as const } : { destination_library_id: n.dest }) })))
    }
    const item: Item = {
      id: `d${Date.now()}`,
      name: n.name || (n.kind === 'magnet' ? t.downloads.page.newMagnet : t.downloads.page.someFile),
      kind: n.kind,
      source: n.file?.name ?? (n.kind === 'magnet' ? t.downloads.source.magnet : (n.host ?? t.downloads.page.someLink)),
      via: n.viaDebrid ? 'debrid' : undefined,
      cached: n.viaDebrid ? (Math.random() < 0.6 ? 1 : 0.1) : undefined,
      destination: n.dest,
      pick: n.pick,
      owner: me.id,
      sizeMb: n.sizeMb ?? 1200 + Math.random() * 4000,
      progress: 0,
      rateMbps: 0,
      history: [],
      state: (n.viaDebrid ? 'caching' : 'queued') as State,
      peers: n.kind === 'url' || n.viaDebrid ? undefined : 12,
    }
    setItems((l) => [item, ...l])
    return true
  }

  const act = (id: string, a: CardAction, tmdb?: string, album?: { artist: string; album: string }) =>
    a === 'movie' || a === 'series'
      ? live && void run(downloadsApi.classify(id, a, tmdb))
      : a === 'album'
        ? live && album && void run(downloadsApi.classifyAlbum(id, album.artist, album.album))
        : live
        ? void run(a === 'cancel' ? downloadsApi.remove(id) : downloadsApi.act(id, a === 'pause' ? 'pause' : 'resume')).then((ok) => {
            // A drop's bytes come from this page (ADR 0047): it stops or goes on sending them.
            if (!ok || items.find((i) => i.id === id)?.kind !== 'upload') return
            if (a === 'cancel') stopDrop(id, true)
            else if (a === 'pause') stopDrop(id)
            else resumeDrop(id)
          })
        : setItems((l) => actDemo(l, id, a))

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    const f = e.dataTransfer.files[0]
    const text = e.dataTransfer.getData('text')
    setDropped({ file: f?.name.toLowerCase().endsWith('.torrent') ? { name: f.name, data: f } : undefined, link: text || undefined, k: Date.now() })
  }
  const ownerOf = (i: Item) => (scope === 'all' ? members.find((m) => m.id === i.owner)?.name : undefined)

  return (
    <div
      className={styles.page}
      onDragOver={(e) => {
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(e) => e.currentTarget === e.target && setDragging(false)}
      onDrop={onDrop}
    >
      <Header
        throughput={curve}
        debridConnected={mod.debrid.connected}
        hosts={hosts}
        isAdmin={isAdmin}
        scope={scope}
        onScope={setScope}
        onPauseAll={() => (live ? void run(downloadsApi.pauseAll()) : setItems(pauseAllDemo))}
        onResumeAll={() => (live ? void run(downloadsApi.resumeAll()) : setItems(resumeAllDemo))}
        stats={{
          rate: shownRate,
          peak: Math.max(0, ...curve),
          active: active.filter((i) => moving(i.state)).length,
          waiting: active.filter((i) => i.state === 'queued' || i.state === 'paused').length,
          remainingMb,
          eta: shownRate ? remainingMb / shownRate : 0,
        }}
      />

      {/* i18n-ignore: module id */}
      {live && activeMods.has('search.torznab') && <SearchPanel onPick={(r) => { form.current?.scrollIntoView({ behavior: 'smooth', block: 'center' }); setDropped((d) => ({ ...(r.magnet ? { link: r.magnet } : { file: { name: r.title, ref: r.ref } }), k: (d?.k ?? 0) + 1 })) }} />}

      <div ref={form}>
      <AddForm
        live={live}
        isAdmin={isAdmin}
        torrents={mod.torrents}
        // i18n-ignore: module id
        directTorrents={live && activeMods.has('downloads.bittorrent')}
        seeding={mod.seeding}
        debrid={mod.debrid}
        hosts={hosts}
        destinations={destinations}
        dragging={dragging}
        dropped={dropped}
        error={error}
        onAdd={add}
      />
      </div>

      <section aria-labelledby="dl-active">
        <h2 id="dl-active" className={styles.h2}>
          {t.downloads.page.active} <span className={styles.count}>{active.length}</span>
        </h2>
        {active.length ? (
          <ul className={styles.cards}>
            {active.map((i, n) => (
              <Card key={i.id} item={i} hostQuota={quotaOf(i)} order={n} ownerName={ownerOf(i)} onAction={(a, tmdb, album) => act(i.id, a, tmdb, album)} />
            ))}
          </ul>
        ) : (
          <p className={styles.empty}>{t.downloads.page.empty}</p>
        )}
      </section>

      {live && <LinkCopies headingClass={styles.h2} />}

      {done.length > 0 && (
        <section aria-labelledby="dl-done">
          <h2 id="dl-done" className={styles.h2}>
            {t.downloads.page.done} <span className={styles.count}>{done.length}</span>
          </h2>
          <ul className={styles.doneGrid}>
            {done.slice(page * DONE_PER_PAGE, (page + 1) * DONE_PER_PAGE).map((i, n) => (
              <Done key={i.id} item={i} order={n} />
            ))}
          </ul>
          {pages > 1 && (
            <nav className={styles.pager} aria-label={t.downloads.page.pages}>
              <button className={styles.icon} onClick={() => setDonePage(page - 1)} disabled={page === 0} aria-label={t.downloads.page.prev}>
                <ChevronLeft size={16} />
              </button>
              <span className={`${styles.pagerAt} tabular`} aria-live="polite">
                {t.downloads.page.pageOf(page + 1, pages)}
              </span>
              <button className={styles.icon} onClick={() => setDonePage(page + 1)} disabled={page === pages - 1} aria-label={t.downloads.page.next}>
                <ChevronRight size={16} />
              </button>
            </nav>
          )}
        </section>
      )}
    </div>
  )
}

/** The module is off on this server, or this account may not download. */
function Blocked({ off, isAdmin, live }: { off: boolean; isAdmin: boolean; live: boolean }) {
  const tx = t.downloads.blocked
  return (
    <div className={styles.page}>
      <h1 className={styles.title}>{t.downloads.title}</h1>
      <div className={styles.blocked}>
        <span className={styles.blockedIcon} aria-hidden="true">
          <ShieldAlert size={30} strokeWidth={1.5} />
        </span>
        <p className={styles.blockedTitle}>{off ? tx.offTitle : tx.deniedTitle}</p>
        <p className={styles.blockedText}>{off ? tx.offText : tx.deniedText}</p>
        {off && isAdmin && live && (
          <Link to="/admin/modules" viewTransition className={buttonClass('contrast', 'md')}>
            {tx.openModules}
          </Link>
        )}
        {off && isAdmin && !live && (
          <Button variant="contrast" size="md" onClick={() => modules.set((m) => ({ ...m, downloads: true }))}>
            {tx.enable}
          </Button>
        )}
      </div>
    </div>
  )
}
