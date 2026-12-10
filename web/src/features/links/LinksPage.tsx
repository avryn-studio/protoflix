import { Check, Copy as CopyIcon, Globe, House, Link2, Network, RefreshCw, TriangleAlert } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Link as RouterLink } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Field, Select, TextInput } from '../../design/primitives/Field'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { formatBytes, formatRelative, t } from '../../i18n'
import { api } from '../../lib/api'
import { copyText } from '../../lib/clipboard'
import { useMe } from '../../lib/serverSession'
import { federation, libraryLevel, withLevel } from '../../lib/federation'
import type { Copy, FederationInfo, Grant, Invite, Level, Link, Meet, Member, Reach, Received } from '../../lib/federation'
import type { ApiItem } from '../../lib/library'
import { titlePath } from '../../lib/routes'
import me from '../me/Me.module.css'
import { PageHead } from '../me/parts'
import { linkError } from './errors'
import { LinkCopies } from './LinkCopies'
import styles from './Links.module.css'

const levels: Level[] = ['none', 'view', 'play', 'copy']

const errorText = linkError

/** How another server reaches this one, said before a code is made. */
function ReachNote({ reach }: { reach: Reach }) {
  const tx = t.account.links.reach
  const isAdmin = useMe()?.role === 'admin'
  const pub = reach.addresses.find((a) => a.scope === 'public')
  const vpn = reach.addresses.filter((a) => a.scope === 'vpn').map((a) => a.address)
  if (reach.from === 'internet' && pub) {
    return (
      <p className={styles.reach} data-tone="ok">
        <Globe size={16} aria-hidden="true" />
        <span>{tx.internet(pub.address)}</span>
      </p>
    )
  }
  if (reach.from === 'local' && vpn.length > 0) {
    return (
      <div className={styles.reach} data-tone="ok">
        <Network size={16} aria-hidden="true" />
        <div>
          <p>{tx.vpn(vpn.join(', '))}</p>
          <p className={styles.muted}>{tx.vpnHow}</p>
        </div>
      </div>
    )
  }
  if (reach.from !== 'local') {
    return (
      <div className={styles.reach} data-tone="warn">
        <TriangleAlert size={16} aria-hidden="true" />
        <div>
          <p>{tx.unverified(pub?.address ?? '')}</p>
          <p className={styles.muted}>{tx.unverifiedHow}</p>
          {isAdmin && (
            <p>
              <RouterLink to="/admin/modules">{tx.setPublic}</RouterLink>
            </p>
          )}
        </div>
      </div>
    )
  }
  // Only at home: one line, the simplest way out, the rest folded (review V1, 3.7).
  return (
    <div className={styles.reach} data-tone="warn">
      <House size={16} aria-hidden="true" />
      <div>
        <p>{tx.local}</p>
        <p className={styles.muted}>{tx.simplest}</p>
        {reach.in_container && <p className={styles.muted}>{tx.container}</p>}
        <details className={styles.more}>
          <summary>{tx.more}</summary>
          <p className={styles.muted}>{tx.localHow}</p>
          {isAdmin && (
            <p>
              <RouterLink to="/admin/modules">{tx.setPublic}</RouterLink>
            </p>
          )}
        </details>
      </div>
    </div>
  )
}

/** How the two servers reach each other: where a VPN, a Docker or a box blocks shows here. */
function RouteLine({ link: l }: { link: Link }) {
  const tx = t.account.links.route
  if (l.state !== 'active') return null
  if (l.dead) {
    return <p className={styles.warning}>{tx.dead(formatRelative(l.last_seen_at ?? l.created_at))}</p>
  }
  const r = l.route
  const down = r.failed_at && (!r.at || Date.parse(r.failed_at) > Date.parse(r.at))
  if (down && r.failed_at) {
    return <p className={styles.warning}>{tx.down(formatRelative(r.failed_at))}</p>
  }
  const parts = [
    r.via === 'direct' && r.at && tx.direct(r.address, formatRelative(r.at)),
    r.via === 'reverse' && r.at && tx.reverse(formatRelative(r.at)),
    r.via === 'punched' && r.at && tx.punched(formatRelative(r.at)),
    r.back && tx.back,
  ].filter(Boolean)
  if (parts.length === 0) return null
  return <p className={styles.muted}>{parts.join(' · ')}</p>
}

// The addresses last added to an invitation, kept in this browser.
const extraKey = 'protoflix.links.extraAddresses' // i18n-ignore: a storage key

function InviteSection({ reach, onChange }: { reach?: Reach; onChange: () => void }) {
  const tx = t.account.links.invite
  const account = useMe()
  const [label, setLabel] = useState('')
  const [extra, setExtra] = useState(() => localStorage.getItem(extraKey) ?? '')
  const [moreOpen, setMoreOpen] = useState(() => extra !== '' || (reach?.from === 'local' && !!reach.in_container))
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [invites, setInvites] = useState<Invite[]>([])
  const [now] = useState(() => Date.now())
  const load = useCallback(() => {
    federation.invites().then(setInvites, () => setInvites([]))
  }, [])
  useEffect(load, [load])
  const create = async () => {
    setBusy(true)
    try {
      const added = extra.split(/[\s,;]+/).filter(Boolean)
      const r = await federation.invite(label, added)
      localStorage.setItem(extraKey, added.join(' '))
      setCode(r.code)
      setLabel('')
      load()
      onChange()
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const pending = invites.filter((i) => !i.used_at && Date.parse(i.expires_at) > now)
  return (
    <section className={me.section}>
      <header className={me.sectionHead}>
        <h2>{tx.title}</h2>
        <p>{tx.lead}</p>
      </header>
      <div className={styles.stack}>
        {reach && <ReachNote reach={reach} />}
        <Field label={tx.label} hint={tx.labelHint}>
          <TextInput value={label} maxLength={80} onChange={(e) => setLabel(e.target.value)} />
        </Field>
        {moreOpen ? (
          <Field label={tx.extra} hint={tx.extraHint}>
            <TextInput value={extra} maxLength={400} placeholder="100.101.102.103:8097" spellCheck={false} onChange={(e) => setExtra(e.target.value)} />
          </Field>
        ) : (
          <div>
            <Button variant="ghost" size="sm" onClick={() => setMoreOpen(true)}>
              {tx.extraOpen}
            </Button>
          </div>
        )}
        <div>
          <Button onClick={create} busy={busy}>
            {tx.create}
          </Button>
        </div>
        {code && (
          <div className={styles.code}>
            <Field label={tx.messageLabel} hint={tx.once}>
              <textarea className={styles.codeText} readOnly value={tx.message(account?.display_name ?? '', code)} rows={6} onFocus={(e) => e.currentTarget.select()} />
            </Field>
            <div className={styles.actions}>
              <Button
                icon={<CopyIcon size={16} aria-hidden="true" />}
                onClick={() => copyText(tx.message(account?.display_name ?? '', code)).then((ok) => toast(ok ? tx.copiedMessage : tx.copyFailed))}
              >
                {tx.copyMessage}
              </Button>
              <Button variant="secondary" onClick={() => copyText(code).then((ok) => toast(ok ? tx.copied : tx.copyFailed))}>
                {tx.copy}
              </Button>
            </div>
          </div>
        )}
        {pending.length > 0 && (
          <div>
            <p className={styles.muted}>{tx.pending(pending.length)}</p>
            <ul className={styles.rows}>
              {pending.map((i) => (
                <li key={i.id} className={styles.row}>
                  <span>{i.label || tx.createdAt(formatRelative(i.created_at))}</span>
                  <span className={styles.muted}>{tx.expires(formatRelative(i.expires_at))}</span>
                  <Button variant="ghost" size="sm" onClick={() => federation.revokeInvite(i.id).then(load, (e) => toast(errorText(e)))}>
                    {tx.revoke}
                  </Button>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
    </section>
  )
}

function AcceptSection({ onLinked }: { onLinked: () => void }) {
  const tx = t.account.links.accept
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const accept = async () => {
    setBusy(true)
    try {
      const l = await federation.accept(code, '')
      toast(tx.done(l.peer_name))
      setCode('')
      onLinked()
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className={me.section}>
      <header className={me.sectionHead}>
        <h2>{tx.title}</h2>
        <p>{tx.lead}</p>
      </header>
      <div className={styles.stack}>
        <Field label={tx.code}>
          <textarea className={styles.codeText} value={code} rows={3} onChange={(e) => setCode(e.target.value)} spellCheck={false} />
        </Field>
        <div>
          <Button onClick={accept} busy={busy} disabled={!code.trim()} icon={<Link2 size={16} aria-hidden="true" />}>
            {tx.action}
          </Button>
        </div>
      </div>
    </section>
  )
}

type Lib = { id: string; name: string; kind: string }

function ShareEditor({ link }: { link: Link }) {
  const tx = t.account.links.share
  const [grants, setGrants] = useState<Grant[] | null>(null)
  const [libs, setLibs] = useState<Lib[]>([])
  const [titles, setTitles] = useState<Record<string, string>>({})
  const [query, setQuery] = useState('')
  const [found, setFound] = useState<ApiItem[]>([])
  useEffect(() => {
    federation.grants(link.id).then(setGrants, () => setGrants([]))
    api<Lib[]>('/api/v1/libraries').then((ls) => setLibs(ls.filter((l) => l.kind === 'movies' || l.kind === 'series')), () => setLibs([]))
  }, [link.id])
  useEffect(() => {
    for (const g of grants ?? []) {
      if (g.scope === 'item' && !titles[g.target_id]) {
        api<{ title: string }>(`/api/v1/items/${encodeURIComponent(g.target_id)}`).then(
          (it) => setTitles((m) => ({ ...m, [g.target_id]: it.title })),
          () => undefined,
        )
      }
    }
  }, [grants, titles])
  useEffect(() => {
    if (query.trim().length < 2) return
    const ctl = new AbortController()
    const id = setTimeout(() => {
      // i18n-ignore: API path
      api<{ items: ApiItem[] }>(`/api/v1/search?q=${encodeURIComponent(query.trim())}&limit=8`, { signal: ctl.signal }).then(
        (r) => setFound(r.items.filter((i) => i.kind === 'movie' || i.kind === 'series')),
        () => undefined,
      )
    }, 250)
    return () => {
      clearTimeout(id)
      ctl.abort()
    }
  }, [query])
  if (!grants) return null
  const shown = query.trim().length < 2 ? [] : found
  const save = (next: Grant[]) => {
    const before = grants
    setGrants(next)
    federation.putGrants(link.id, next).then(
      (g) => {
        setGrants(g)
        toast(tx.saved)
      },
      (e) => {
        setGrants(before)
        toast(errorText(e))
      },
    )
  }
  const levelSelect = (value: Level, onPick: (l: Level) => void, label: string) => (
    <span className={styles.levelPick}>
      <Select aria-label={label} value={value} onChange={(e) => onPick(e.target.value as Level)}>
        {levels.map((l) => (
          <option key={l} value={l}>
            {tx.levels[l]}
          </option>
        ))}
      </Select>
    </span>
  )
  const items = grants.filter((g) => g.scope === 'item')
  return (
    <div className={styles.block}>
      <h3>{tx.title}</h3>
      <p className={styles.muted}>{tx.lead}</p>
      <p className={styles.muted}>{tx.levelHelp}</p>
      <ul className={styles.rows}>
        {libs.map((l) => (
          <li key={l.id} className={styles.row}>
            <span>{tx.library(l.name)}</span>
            {levelSelect(libraryLevel(grants, l.id), (lv) => save(withLevel(grants, 'library', l.id, lv)), l.name)}
          </li>
        ))}
      </ul>
      <h4>{tx.titles}</h4>
      {items.length === 0 && <p className={styles.muted}>{tx.noTitles}</p>}
      <ul className={styles.rows}>
        {items.map((g) => (
          <li key={g.target_id} className={styles.row}>
            <RouterLink to={titlePath(g.target_id)}>{titles[g.target_id] ?? '…'}</RouterLink>
            {levelSelect(g.level, (lv) => save(withLevel(grants, 'item', g.target_id, lv)), titles[g.target_id] ?? '')}
            <Button variant="ghost" size="sm" onClick={() => save(withLevel(grants, 'item', g.target_id, null))}>
              {t.account.links.invite.revoke}
            </Button>
          </li>
        ))}
      </ul>
      <Field label={tx.find} hint={tx.findHint}>
        <TextInput value={query} onChange={(e) => setQuery(e.target.value)} type="search" />
      </Field>
      {shown.length > 0 && (
        <ul className={styles.rows}>
          {shown.map((it) => (
            <li key={it.id} className={styles.row}>
              <span>{it.year ? `${it.title} (${it.year})` : it.title}</span>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => {
                  setQuery('')
                  save(withLevel(grants, 'item', it.id, 'play'))
                }}
              >
                {tx.levels.play}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {grants.some((g) => g.level === 'copy') && <p className={styles.warning}>{tx.copyWarning}</p>}
    </div>
  )
}

function ReceivedList({ link }: { link: Link }) {
  const tx = t.account.links.received
  const [libs, setLibs] = useState<Received[] | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const [items, setItems] = useState<ApiItem[]>([])
  useEffect(() => {
    federation.received(link.id).then(setLibs, () => setLibs([]))
  }, [link.id, link.synced_at])
  useEffect(() => {
    if (!open) return
    federation.receivedItems(open).then((p) => setItems(p.items), () => setItems([]))
  }, [open])
  if (!libs) return null
  return (
    <div className={styles.block}>
      <h3>{tx.title}</h3>
      {libs.length === 0 && <p className={styles.muted}>{tx.empty}</p>}
      <ul className={styles.rows}>
        {libs.map((l) => (
          <li key={l.library_id} className={styles.rowCol}>
            <div className={styles.row}>
              <span>{l.name}</span>
              <span className={styles.muted}>{tx.count(l.item_count, t.account.links.share.levels[l.level])}</span>
              <Button variant="ghost" size="sm" onClick={() => setOpen(open === l.library_id ? null : l.library_id)}>
                {open === l.library_id ? tx.hide : tx.show}
              </Button>
            </div>
            {open === l.library_id && (
              <ul className={styles.titles}>
                {items.map((it) => (
                  <li key={it.id}>
                    <RouterLink to={titlePath(it.id)}>{it.year ? `${it.title} (${it.year})` : it.title}</RouterLink>
                  </li>
                ))}
              </ul>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

function CopiesList({ link }: { link: Link }) {
  const tx = t.account.links.copies
  const [copies, setCopies] = useState<Copy[]>([])
  useEffect(() => {
    let stop = false
    const load = () =>
      federation.copies(link.id).then(
        (c) => {
          if (stop) return
          setCopies(c)
          if (c.some((x) => x.state === 'queued' || x.state === 'running')) setTimeout(load, 2000)
        },
        () => undefined,
      )
    load()
    return () => {
      stop = true
    }
  }, [link.id])
  if (copies.length === 0) return null
  return (
    <div className={styles.block}>
      <h3>{tx.title}</h3>
      <ul className={styles.rows}>
        {copies.map((c) => (
          <li key={c.id} className={styles.row}>
            <span>{c.title}</span>
            <span className={styles.muted}>
              {tx.state[c.state]}
              {c.state === 'running' && ` · ${tx.progress(formatBytes(c.bytes_done), formatBytes(c.bytes_total))}`}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Who else on this server sees what a link brings, each in their own rights. */
function ViewersEditor({ link, household }: { link: Link; household: Member[] }) {
  const tx = t.account.links.viewers
  const [ids, setIds] = useState<string[] | null>(null)
  useEffect(() => {
    federation.viewers(link.id).then((v) => setIds(v.account_ids), () => setIds([]))
  }, [link.id])
  const others = household.filter((m) => m.id !== link.owner_id)
  if (!ids || others.length === 0) return null
  const toggle = (id: string, on: boolean) => {
    const next = on ? [...ids, id] : ids.filter((x) => x !== id)
    setIds(next)
    federation.putViewers(link.id, next).then(
      (v) => setIds(v.account_ids),
      (e) => {
        setIds(ids)
        toast(errorText(e))
      },
    )
  }
  return (
    <div className={styles.block}>
      <h3>{tx.title}</h3>
      <p className={styles.muted}>{tx.lead}</p>
      <ul className={styles.rows}>
        {others.map((m) => (
          <li key={m.id} className={styles.row}>
            <span>
              {m.display_name}
              {m.role === 'child' && <span className={styles.muted}> · {tx.child}</span>}
            </span>
            <Switch label={tx.sees(m.display_name)} checked={ids.includes(m.id)} onChange={(on) => toggle(m.id, on)} />
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Administrators make links; they may let other accounts make them too. */
function AllowedAccounts({ household }: { household: Member[] }) {
  const tx = t.account.links.allowed
  const [ids, setIds] = useState<string[] | null>(null)
  useEffect(() => {
    federation.allowed().then((v) => setIds(v.account_ids), () => setIds(null))
  }, [])
  const adults = household.filter((m) => m.role === 'adult')
  if (!ids || adults.length === 0) return null
  const toggle = (id: string, on: boolean) => {
    const before = ids
    setIds(on ? [...ids, id] : ids.filter((x) => x !== id))
    federation.setAllowed(id, on).catch((e) => {
      setIds(before)
      toast(errorText(e))
    })
  }
  return (
    <section className={me.section}>
      <header className={me.sectionHead}>
        <h2>{tx.title}</h2>
        <p>{tx.lead}</p>
      </header>
      <ul className={styles.rows}>
        {adults.map((m) => (
          <li key={m.id} className={styles.row}>
            <span>{m.display_name}</span>
            <Switch label={tx.may(m.display_name)} checked={ids.includes(m.id)} onChange={(on) => toggle(m.id, on)} />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The meeting point (ADR 0052): for two servers neither can reach, off until an administrator turns it on. */
function MeetSection() {
  const tx = t.account.links.meet
  const [m, setM] = useState<Meet | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    federation.meet().then(setM, () => setM(null))
  }, [])
  if (!m) return null
  const on = m.feature ? m.feature.state !== 'disabled' : m.on
  const toggle = async (next: boolean) => {
    setBusy(true)
    try {
      setM(await federation.setMeet(next))
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className={me.section}>
      <header className={me.sectionHead}>
        <h2>{tx.title}</h2>
        <p>{tx.lead}</p>
      </header>
      <div className={styles.row}>
        <span>
          {tx.switch}
          <br />
          <span className={styles.muted}>{on && (m.seen || m.seen_ipv6) ? tx.seen([m.seen, m.seen_ipv6].filter(Boolean).join(tx.and)) : tx.privacy}</span>
        </span>
        <Switch label={tx.switch} checked={on} disabled={busy} onChange={(v) => void toggle(v)} />
      </div>
    </section>
  )
}

function RemoveLink({ peer, onConfirm, onClose }: { peer: string; onConfirm: () => Promise<void>; onClose: () => void }) {
  const tx = t.account.links.list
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
              onConfirm().finally(() => setBusy(false))
            }}
          >
            {tx.remove}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}

function LinkCard({ link, household, onChange }: { link: Link; household: Member[]; onChange: () => void }) {
  const tx = t.account.links.list
  const tb = t.account.links.bounds
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState(false)
  const act = async (f: () => Promise<Link | void>) => {
    setBusy(true)
    try {
      await f()
      onChange()
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const l = link
  const peer = l.label || l.peer_name
  return (
    <section className={me.section}>
      <header className={styles.linkHead}>
        <div>
          <h2>{tx.with(peer, l.peer_account)}</h2>
          <p className={styles.muted}>
            <span className={styles.state} data-state={l.state}>
              {tx.state[l.state]}
            </span>{' '}
            · {l.peer_fingerprint} · {l.synced_at ? tx.synced(formatRelative(l.synced_at)) : tx.neverSynced}
          </p>
          {l.sync_error && <p className={styles.warning}>{tx.syncError(l.sync_error)}</p>}
          <RouteLine link={l} />
        </div>
        {l.mine && (
          <div className={styles.actions}>
            <Button variant="secondary" size="sm" busy={busy} icon={<RefreshCw size={15} aria-hidden="true" />} onClick={() => act(() => federation.sync(l.id))}>
              {l.state === 'revoked_by_peer' ? tx.retry : tx.sync}
            </Button>
            {l.state !== 'revoked_by_peer' && (
              <Button variant="secondary" size="sm" onClick={() => act(() => federation.update(l.id, { suspended: l.state === 'active' }))}>
                {l.state === 'active' ? tx.suspend : tx.resume}
              </Button>
            )}
            <Button variant="danger" size="sm" onClick={() => setRemoving(true)}>
              {tx.remove}
            </Button>
            {removing && (
              <RemoveLink
                peer={peer}
                onClose={() => setRemoving(false)}
                onConfirm={() =>
                  federation.remove(l.id).then(
                    () => {
                      toast(tx.removed)
                      setRemoving(false)
                      onChange()
                    },
                    (e) => toast(errorText(e)),
                  )
                }
              />
            )}
          </div>
        )}
      </header>
      <ReceivedList link={l} />
      <CopiesList link={l} />
      {l.mine && l.state !== 'revoked_by_peer' && <ViewersEditor link={l} household={household} />}
      {l.mine && l.state !== 'revoked_by_peer' && (
        <>
          <ShareEditor link={l} />
          <div className={styles.block}>
            <h3>{tb.title}</h3>
            <div className={styles.row}>
              <Field label={tb.streams} hint={tb.streamsHint} inline>
                <TextInput
                  type="number"
                  min={0}
                  max={20}
                  value={l.max_streams}
                  onChange={(e) => {
                    const n = Number(e.target.value)
                    if (Number.isInteger(n) && n >= 0 && n <= 20) act(() => federation.update(l.id, { max_streams: n }))
                  }}
                />
              </Field>
              <Field label={tb.rate} hint={tb.rateHint} inline>
                <Select value={l.max_mbps} onChange={(e) => act(() => federation.update(l.id, { max_mbps: Number(e.target.value) }))}>
                  {[...new Set([0, 5, 10, 20, 40, 80, 200, l.max_mbps])].sort((a, b) => a - b).map((n) => (
                    <option key={n} value={n}>
                      {n === 0 ? tb.rateNone : tb.rateMbps(n)}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <div className={styles.row}>
              <span>
                {tb.transcode}
                <br />
                <span className={styles.muted}>{tb.transcodeHint}</span>
              </span>
              <Switch label={tb.transcode} checked={l.transcode_allowed} onChange={(on) => act(() => federation.update(l.id, { transcode_allowed: on }))} />
            </div>
          </div>
        </>
      )}
    </section>
  )
}

export function LinksPage() {
  const tx = t.account.links
  const [info, setInfo] = useState<FederationInfo | null>(null)
  const [links, setLinks] = useState<Link[] | null>(null)
  const [household, setHousehold] = useState<Member[]>([])
  const isAdmin = useMe()?.role === 'admin'
  const load = useCallback(() => {
    federation.info().then(
      (i) => {
        setInfo(i)
        if (i.may_link) federation.household().then(setHousehold, () => setHousehold([]))
      },
      () => setInfo(null),
    )
    federation.links().then(setLinks, () => setLinks([]))
  }, [])
  useEffect(load, [load])
  return (
    <div className={me.page}>
      <PageHead
        title={tx.title}
        sub={
          info ? (
            <>
              {tx.lead} <span className={styles.nowrap}>{tx.fingerprint(info.fingerprint)}</span>
            </>
          ) : (
            tx.lead
          )
        }
      />
      {info && !info.may_link && (links?.length ?? 0) === 0 && <EmptyState icon={Link2} title={tx.title} text={tx.notAllowed} tone="calm" />}
      <div className={styles.grid}>
        {info?.may_link && <InviteSection reach={info.reach} onChange={load} />}
        {info?.may_link && <AcceptSection onLinked={load} />}
      </div>
      {links && links.length > 0 && <h2 className={styles.listTitle}>{tx.list.title}</h2>}
      {links && links.length === 0 && info?.may_link && (
        <p className={styles.muted}>
          <Check size={14} aria-hidden="true" /> {tx.list.empty}
        </p>
      )}
      <div className={styles.links}>
        {isAdmin && <AllowedAccounts household={household} />}
        {isAdmin && info?.may_link && <MeetSection />}
        {links?.map((l) => (
          <LinkCard key={l.id} link={l} household={household} onChange={load} />
        ))}
      </div>
      {/* Copies asked here are also beside the downloads, when that module is on. */}
      <LinkCopies headingClass={styles.listTitle} onLinksPage />
    </div>
  )
}
