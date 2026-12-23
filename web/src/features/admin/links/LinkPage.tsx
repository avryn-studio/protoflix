import { ChevronLeft, Link2Off, RefreshCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link as RouterLink, useNavigate } from 'react-router-dom'
import { invalidate, put, useResource } from '../../../api/store'
import { Button } from '../../../design/primitives/Button'
import { buttonClass } from '../../../design/primitives/buttonClass'
import { Dialog } from '../../../design/primitives/Dialog'
import { EmptyState } from '../../../design/primitives/EmptyState'
import { Select, TextInput } from '../../../design/primitives/Field'
import { Skeleton } from '../../../design/primitives/Skeleton'
import { Switch } from '../../../design/primitives/Switch'
import { toast } from '../../../design/primitives/toast'
import { formatBytes, formatRelative, t } from '../../../i18n'
import { api } from '../../../lib/api'
import { federation, libraryLevel, withLevel } from '../../../lib/federation'
import type { Grant, Level, Link } from '../../../lib/federation'
import type { ApiItem } from '../../../lib/library'
import { titlePath } from '../../../lib/routes'
import { linkError } from '../../links/errors'
import { Group, Row } from '../server/parts'
import parts from '../server/parts.module.css'
import { routeOf } from '../server/sections'
import { LinkCable } from './LinkCable'
import { grantsResource, healthOf, householdResource, linkCopiesResource, linksResource, peerOf, receivedResource, refreshLinks, viewersResource } from './linkData'
import { stateWords } from './words'
import styles from './Links.module.css'

/* One link between this server and another: where it stands, what each side gives, who sees it here. */

const levels: Level[] = ['none', 'view', 'play', 'copy']

const Back = () => (
  <RouterLink to={routeOf('links')} viewTransition className={styles.back} data-own-back="">
    <ChevronLeft size={17} aria-hidden="true" />
    {t.server.area.linkPage.all}
  </RouterLink>
)

export function LinkPage({ id }: { id: string }) {
  const links = useResource(linksResource)
  const tp = t.server.area.linkPage
  const l = links.data?.find((x) => x.id === id)
  if (!l)
    return (
      <>
        <Back />
        {links.data ? (
          <EmptyState
            icon={Link2Off}
            title={tp.gone}
            action={
              <RouterLink to={routeOf('links')} className={buttonClass('secondary', 'md')}>
                {tp.all}
              </RouterLink>
            }
          />
        ) : links.status === 'error' ? (
          <p className={parts.wait}>{tp.failed}</p>
        ) : (
          <Skeleton shape="card" height={160} />
        )}
      </>
    )
  return <OneLink link={l} />
}

function OneLink({ link: l }: { link: Link }) {
  const tx = t.server.links.list
  const tp = t.server.area.linkPage
  const household = useResource(householdResource).data
  const [busy, setBusy] = useState(false)
  const act = async (f: () => Promise<Link | void>) => {
    setBusy(true)
    try {
      const next = await f()
      if (next) put(linksResource, [], (linksNow() ?? []).map((x) => (x.id === next.id ? next : x)))
      refreshLinks()
    } catch (e) {
      toast(linkError(e))
      refreshLinks()
    } finally {
      setBusy(false)
    }
  }
  const all = useResource(linksResource).data
  const linksNow = () => all
  const peer = peerOf(l)
  const health = healthOf(l)
  const undone = l.state === 'revoked_by_peer'
  const owner = l.mine ? undefined : household?.find((m) => m.id === l.owner_id)?.display_name

  return (
    <>
      <Back />
      <header className={styles.top}>
        <h1>{tx.with(peer, l.peer_account)}</h1>
        <LinkCable peer={peer} health={health} busy={busy} large />
        <div className={styles.standing}>
          <div role="status">
            <p>
              <span className={styles.health} data-health={health}>
                {stateWords(l)}
              </span>
              <span className={styles.muted}>
                {l.synced_at ? tx.synced(formatRelative(l.synced_at)) : tx.neverSynced}
                {owner && ` · ${tp.ownedBy(owner)}`}
              </span>
            </p>
            {l.sync_error && <p className={styles.warning}>{tx.syncError(l.sync_error)}</p>}
            <RouteLine link={l} />
            <p className={styles.muted}>
              <code className={styles.fingerprint}>{l.peer_fingerprint}</code>
            </p>
          </div>
          <Button variant="secondary" busy={busy} icon={<RefreshCw size={16} aria-hidden="true" />} onClick={() => act(() => federation.sync(l.id))}>
            {undone ? tx.retry : tx.sync}
          </Button>
        </div>
      </header>

      <Received link={l} />
      <Copies link={l} />
      {!undone && <Shares link={l} />}
      {!undone && <Viewers link={l} />}
      {!undone && <Limits link={l} act={act} />}
      <End link={l} busy={busy} act={act} />
    </>
  )
}

/** How the two servers reach each other: where a VPN, a Docker or a box blocks shows here. */
function RouteLine({ link: l }: { link: Link }) {
  const tx = t.server.links.route
  if (l.state !== 'active') return null
  const r = l.route
  const health = healthOf(l)
  if (health === 'dead') return <p className={styles.warning}>{tx.dead(formatRelative(l.last_seen_at ?? l.created_at))}</p>
  if (health === 'down' && r.failed_at) return <p className={styles.warning}>{tx.down(formatRelative(r.failed_at))}</p>
  const line = [
    r.via === 'direct' && r.at && tx.direct(r.address, formatRelative(r.at)),
    r.via === 'reverse' && r.at && tx.reverse(formatRelative(r.at)),
    r.via === 'punched' && r.at && tx.punched(formatRelative(r.at)),
    r.back && tx.back,
  ].filter(Boolean)
  return line.length ? <p className={styles.muted}>{line.join(' · ')}</p> : null
}

/* ---------- What it brings ---------- */

function Received({ link }: { link: Link }) {
  const tx = t.server.links.received
  const libs = useResource(receivedResource, link.id).data
  const [open, setOpen] = useState<string | null>(null)
  const [items, setItems] = useState<ApiItem[] | null>(null)
  useEffect(() => {
    if (!open) return
    let live = true
    federation.receivedItems(open).then(
      (p) => live && setItems(p.items),
      () => live && setItems([]),
    )
    return () => {
      live = false
    }
  }, [open])
  if (!libs) return null
  return (
    <Group title={tx.title}>
      {libs.length === 0 && <Row hint={tx.empty} />}
      {libs.map((l) => (
        <Row
          key={l.library_id}
          title={l.name}
          hint={tx.count(l.item_count, t.account.links.share.levels[l.level])}
          below={
            open === l.library_id && (
              <ul className={styles.titles} id={`received-${l.library_id}`}>
                {items?.map((it) => (
                  <li key={it.id}>
                    <RouterLink to={titlePath(it.id)}>{it.year ? `${it.title} (${it.year})` : it.title}</RouterLink>
                  </li>
                )) ?? <Skeleton width={180} height={14} count={3} />}
              </ul>
            )
          }
        >
          <Button
            variant="secondary"
            aria-expanded={open === l.library_id}
            aria-controls={open === l.library_id ? `received-${l.library_id}` : undefined}
            onClick={() => {
              setItems(null)
              setOpen(open === l.library_id ? null : l.library_id)
            }}
          >
            {open === l.library_id ? tx.hide : tx.show}
          </Button>
        </Row>
      ))}
    </Group>
  )
}

function Copies({ link }: { link: Link }) {
  const tx = t.account.links.copies
  const copies = useResource(linkCopiesResource, link.id).data ?? []
  const moving = copies.some((x) => x.state === 'queued' || x.state === 'running')
  useEffect(() => {
    if (!moving) return
    const id = setInterval(() => invalidate(linkCopiesResource), 2000)
    return () => clearInterval(id)
  }, [moving])
  if (copies.length === 0) return null
  return (
    <Group title={t.server.links.copies.title}>
      {copies.map((c) => (
        <Row key={c.id} title={c.title}>
          <span className={styles.muted}>
            {tx.state[c.state]}
            {c.state === 'running' && ` · ${tx.progress(formatBytes(c.bytes_done), formatBytes(c.bytes_total))}`}
          </span>
        </Row>
      ))}
    </Group>
  )
}

/* ---------- What it gives ---------- */

type Lib = { id: string; name: string; kind: string }

function LevelPick({ value, label, onPick }: { value: Level; label: string; onPick: (l: Level) => void }) {
  return (
    <Select aria-label={label} value={value} onChange={(e) => onPick(e.target.value as Level)}>
      {levels.map((l) => (
        <option key={l} value={l}>
          {t.account.links.share.levels[l]}
        </option>
      ))}
    </Select>
  )
}

function Shares({ link }: { link: Link }) {
  const tx = t.server.links.share
  const words = t.account.links.share
  const kept = useResource(grantsResource, link.id).data
  const [draft, setDraft] = useState<Grant[] | null>(null)
  const grants = draft ?? kept
  const [libs, setLibs] = useState<Lib[]>([])
  const [titles, setTitles] = useState<Record<string, string>>({})
  useEffect(() => {
    api<Lib[]>('/api/v1/libraries').then((ls) => setLibs(ls.filter((l) => l.kind === 'movies' || l.kind === 'series')), () => setLibs([]))
  }, [])
  useEffect(() => {
    for (const g of grants ?? []) {
      if (g.scope !== 'item' || titles[g.target_id]) continue
      api<{ title: string }>(`/api/v1/items/${encodeURIComponent(g.target_id)}`).then(
        (it) => setTitles((m) => ({ ...m, [g.target_id]: it.title })),
        () => undefined,
      )
    }
  }, [grants, titles])
  if (!grants) return null
  const save = (next: Grant[]) => {
    setDraft(next)
    federation.putGrants(link.id, next).then(
      (g) => {
        put(grantsResource, [link.id], g)
        setDraft(null)
        toast(words.saved)
      },
      (e) => {
        setDraft(null)
        toast(linkError(e))
      },
    )
  }
  const items = grants.filter((g) => g.scope === 'item')
  return (
    <Group
      title={tx.title}
      hint={
        <>
          {tx.lead} {words.levelHelp}
        </>
      }
    >
      {libs.map((l) => (
        <Row key={l.id} title={l.name}>
          <LevelPick label={l.name} value={libraryLevel(grants, l.id)} onPick={(lv) => save(withLevel(grants, 'library', l.id, lv))} />
        </Row>
      ))}
      {items.map((g) => (
        <Row key={g.target_id} title={<RouterLink to={titlePath(g.target_id)}>{titles[g.target_id] ?? '…'}</RouterLink>} hint={tx.titles}>
          <span className={styles.itemShare}>
            <LevelPick label={titles[g.target_id] ?? ''} value={g.level} onPick={(lv) => save(withLevel(grants, 'item', g.target_id, lv))} />
            <Button variant="ghost" onClick={() => save(withLevel(grants, 'item', g.target_id, null))}>
              {t.server.links.invite.revoke}
            </Button>
          </span>
        </Row>
      ))}
      <AddTitle onAdd={(it) => save(withLevel(grants, 'item', it.id, 'play'))} />
      {grants.some((g) => g.level === 'copy') && (
        <div className={parts.row}>
          <p className={styles.warning}>{words.copyWarning}</p>
        </div>
      )}
    </Group>
  )
}

/** A film or a series shared on its own, found by its name. */
function AddTitle({ onAdd }: { onAdd: (it: ApiItem) => void }) {
  const tx = t.server.links.share
  const [query, setQuery] = useState('')
  const [found, setFound] = useState<ApiItem[]>([])
  const asked = query.trim()
  useEffect(() => {
    if (asked.length < 2) return
    const ctl = new AbortController()
    const id = setTimeout(() => {
      // i18n-ignore: API path
      api<{ items: ApiItem[] }>(`/api/v1/search?q=${encodeURIComponent(asked)}&limit=8`, { signal: ctl.signal }).then(
        (r) => setFound(r.items.filter((i) => i.kind === 'movie' || i.kind === 'series')),
        () => undefined,
      )
    }, 250)
    return () => {
      clearTimeout(id)
      ctl.abort()
    }
  }, [asked])
  const shown = asked.length < 2 ? [] : found
  return (
    <div className={parts.row}>
      <label className={parts.setting}>
        <span className={parts.what}>
          <b>{tx.find}</b>
          <small>{tx.findHint}</small>
        </span>
        <span className={parts.control}>
          <TextInput value={query} onChange={(e) => setQuery(e.target.value)} type="search" />
        </span>
      </label>
      {shown.length > 0 && (
        <ul className={styles.found}>
          {shown.map((it) => {
            const name = it.year ? `${it.title} (${it.year})` : it.title
            return (
              <li key={it.id}>
                <span>{name}</span>
                <Button
                  variant="secondary"
                  aria-label={`${t.account.links.share.levels.play} : ${name}`}
                  onClick={() => {
                    setQuery('')
                    onAdd(it)
                  }}
                >
                  {t.account.links.share.levels.play}
                </Button>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

/* ---------- Who sees it here ---------- */

/** Who else on this server sees what a link brings, each in their own rights. */
function Viewers({ link }: { link: Link }) {
  const tx = t.server.links.viewers
  const kept = useResource(viewersResource, link.id).data
  const household = useResource(householdResource).data ?? []
  const [draft, setDraft] = useState<string[] | null>(null)
  const ids = draft ?? kept
  const others = household.filter((m) => m.id !== link.owner_id)
  if (!ids || others.length === 0) return null
  const toggle = (id: string, on: boolean) => {
    const next = on ? [...ids, id] : ids.filter((x) => x !== id)
    setDraft(next)
    federation.putViewers(link.id, next).then(
      (v) => {
        put(viewersResource, [link.id], v.account_ids)
        setDraft(null)
      },
      (e) => {
        setDraft(null)
        toast(linkError(e))
      },
    )
  }
  return (
    <Group title={tx.title} hint={tx.lead}>
      {others.map((m) => (
        <Row key={m.id} title={m.display_name} hint={m.role === 'child' ? tx.child : undefined} asLabel>
          <Switch label={tx.sees(m.display_name)} checked={ids.includes(m.id)} onChange={(on) => toggle(m.id, on)} />
        </Row>
      ))}
    </Group>
  )
}

/* ---------- Limits ---------- */

type Act = (f: () => Promise<Link | void>) => Promise<void>

function Limits({ link: l, act }: { link: Link; act: Act }) {
  const tb = t.server.links.bounds
  const [draft, setDraft] = useState<string | null>(null)
  const commit = () => {
    if (draft === null) return
    const n = Number(draft)
    setDraft(null)
    if (draft.trim() !== '' && Number.isInteger(n) && n >= 0 && n <= 20 && n !== l.max_streams) void act(() => federation.update(l.id, { max_streams: n }))
  }
  return (
    <Group title={tb.title}>
      <Row title={tb.streams} hint={tb.streamsHint} asLabel>
        <span className={styles.number}>
          <TextInput
            type="number"
            min={0}
            max={20}
            value={draft ?? l.max_streams}
            onChange={(e) => setDraft(e.target.value)}
            onBlur={commit}
            onKeyDown={(e) => {
              if (e.key === 'Enter') commit()
            }}
          />
        </span>
      </Row>
      <Row title={tb.rate} hint={tb.rateHint}>
          <Select aria-label={tb.rate} value={l.max_mbps} onChange={(e) => void act(() => federation.update(l.id, { max_mbps: Number(e.target.value) }))}>
            {[...new Set([0, 5, 10, 20, 40, 80, 200, l.max_mbps])]
              .sort((a, b) => a - b)
              .map((n) => (
                <option key={n} value={n}>
                  {n === 0 ? tb.rateNone : tb.rateMbps(n)}
                </option>
              ))}
          </Select>
      </Row>
      <Row title={tb.transcode} hint={tb.transcodeHint} asLabel>
        <Switch label={tb.transcode} checked={l.transcode_allowed} onChange={(on) => void act(() => federation.update(l.id, { transcode_allowed: on }))} />
      </Row>
    </Group>
  )
}

/* ---------- Its end ---------- */

function End({ link: l, busy, act }: { link: Link; busy: boolean; act: Act }) {
  const tx = t.server.links.list
  const tp = t.server.area.linkPage
  const navigate = useNavigate()
  const [removing, setRemoving] = useState(false)
  const peer = peerOf(l)
  const suspended = l.state === 'suspended'
  const remove = () =>
    federation.remove(l.id).then(
      () => {
        toast(tx.removed)
        setRemoving(false)
        navigate(routeOf('links'), { viewTransition: true })
        refreshLinks()
      },
      (e) => toast(linkError(e)),
    )
  return (
    <Group title={tp.danger}>
      {l.state !== 'revoked_by_peer' && (
        <Row hint={tp.suspendHint}>
          <Button variant="secondary" disabled={busy} onClick={() => act(() => federation.update(l.id, { suspended: !suspended }))}>
            {suspended ? tx.resume : tx.suspend}
          </Button>
        </Row>
      )}
      <Row hint={tx.removeConfirm(peer)}>
        <Button variant="danger" onClick={() => setRemoving(true)}>
          {tx.remove}
        </Button>
      </Row>
      {removing && <RemoveLink peer={peer} onClose={() => setRemoving(false)} onConfirm={remove} />}
    </Group>
  )
}

function RemoveLink({ peer, onConfirm, onClose }: { peer: string; onConfirm: () => Promise<void>; onClose: () => void }) {
  const tx = t.server.links.list
  const [busy, setBusy] = useState(false)
  return (
    <Dialog label={tx.remove} onClose={onClose}>
      <div className={styles.dialog}>
        <h2>{tx.removeTitle(peer)}</h2>
        <p className={styles.muted}>{tx.removeConfirm(peer)}</p>
        <footer>
          <Button variant="secondary" onClick={onClose} autoFocus>
            {t.common.cancel}
          </Button>
          <Button
            variant="danger"
            busy={busy}
            onClick={() => {
              setBusy(true)
              void onConfirm().finally(() => setBusy(false))
            }}
          >
            {tx.remove}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}
