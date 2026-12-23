import { ChevronRight, Link2, Plus } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Link as RouterLink } from 'react-router-dom'
import { useResource, invalidate } from '../../../api/store'
import { Button } from '../../../design/primitives/Button'
import { buttonClass } from '../../../design/primitives/buttonClass'
import { EmptyState } from '../../../design/primitives/EmptyState'
import { Skeleton } from '../../../design/primitives/Skeleton'
import { Switch } from '../../../design/primitives/Switch'
import { toast } from '../../../design/primitives/toast'
import { formatRelative, t } from '../../../i18n'
import { federation } from '../../../lib/federation'
import type { Invite, Link } from '../../../lib/federation'
import { linkError } from '../../links/errors'
import { LinkCopies } from '../../links/LinkCopies'
import { Group, Row } from '../server/parts'
import parts from '../server/parts.module.css'
import { routeOf } from '../server/sections'
import { PageHeader } from '../ui'
import { AcceptPanel, InvitePanel, ReachNote } from './Connect'
import { LinkCable } from './LinkCable'
import { allowedResource, grantsResource, healthOf, householdResource, invitesResource, linkInfoResource, linksResource, meetResource, peerOf, receivedResource } from './linkData'
import { LinkPage } from './LinkPage'
import { stateWords } from './words'
import styles from './Links.module.css'

/*
 * Gestion › Serveur › Liens entre serveurs (ADR 0050): the links, each with
 * its own page; how to make one; how others reach this server. Only here, and
 * only for administrators: they set every link, whoever made it.
 */

const INVITE = 'inviter' // i18n-ignore: route
const ACCEPT = 'accepter' // i18n-ignore: route

export function LinksPage({ rest }: { rest: string }) {
  if (rest && rest !== INVITE && rest !== ACCEPT) return <LinkPage key={rest} id={rest} />
  return <LinkList open={rest === INVITE ? INVITE : rest === ACCEPT ? ACCEPT : null} />
}

function LinkList({ open }: { open: typeof INVITE | typeof ACCEPT | null }) {
  const links = useResource(linksResource)
  const info = useResource(linkInfoResource).data
  const invites = useResource(invitesResource).data ?? []
  const [now] = useState(() => Date.now())
  const pending = invites.filter((i) => !i.used_at && Date.parse(i.expires_at) > now)
  const ta = t.server.area
  const tl = t.server.links
  const tp = ta.linkPage
  const list = links.data
  const empty = list?.length === 0

  const ways = (
    <div className={styles.actions}>
      <RouterLink to={routeOf('links', INVITE)} className={buttonClass('contrast', 'md')} aria-current={open === INVITE ? 'page' : undefined}>
        <Plus size={17} aria-hidden="true" />
        {tl.invite.title}
      </RouterLink>
      <RouterLink to={routeOf('links', ACCEPT)} className={buttonClass('secondary', 'md')} aria-current={open === ACCEPT ? 'page' : undefined}>
        <Link2 size={17} aria-hidden="true" />
        {tl.accept.title}
      </RouterLink>
    </div>
  )

  return (
    <>
      <PageHeader title={ta.sections.links.title} description={ta.sections.links.lead} actions={empty && !open ? undefined : ways} />
      {open === INVITE && <InvitePanel reach={info?.reach} />}
      {open === ACCEPT && <AcceptPanel />}

      {links.status === 'error' && !list && <p className={parts.wait}>{tp.failed}</p>}
      {!list && links.status !== 'error' && (
        <div className={parts.section}>
          <Skeleton shape="card" height={96} />
        </div>
      )}
      {empty && !open && (
        <div className={parts.section}>
          <EmptyState icon={Link2} title={tp.emptyTitle} text={tp.emptyText} action={ways} />
        </div>
      )}
      {list && list.length > 0 && (
        <Group title={tp.yours} plain>
          <ul className={styles.links}>
            {list.map((l, i) => (
              <LinkRow key={l.id} link={l} order={i} />
            ))}
          </ul>
        </Group>
      )}
      {pending.length > 0 && <Pending invites={pending} />}

      <Group title={tp.identity} hint={tp.identityLead}>
        {info?.reach && open !== INVITE && (
          <div className={parts.row}>
            <ReachNote reach={info.reach} />
          </div>
        )}
        <Meet />
        {info && (
          <Row title={tp.fingerprint} hint={tp.fingerprintHint}>
            <code className={styles.fingerprint}>{info.fingerprint}</code>
          </Row>
        )}
      </Group>
      <AllowedAccounts />
      {/* Copies asked here are also beside the downloads, when that module is on. */}
      <div className={parts.section}>
        <LinkCopies headingClass={styles.heading} onLinksPage />
      </div>
    </>
  )
}

/* ---------- One link ---------- */

function LinkRow({ link: l, order }: { link: Link; order: number }) {
  const tp = t.server.area.linkPage
  const received = useResource(receivedResource, l.id).data
  const grants = useResource(grantsResource, l.id).data
  const household = useResource(householdResource).data
  const health = healthOf(l)
  const owner = l.mine ? undefined : household?.find((m) => m.id === l.owner_id)?.display_name
  return (
    <li className={styles.linkItem} style={{ '--i': order } as CSSProperties}>
      <RouterLink to={routeOf('links', l.id)} viewTransition className={styles.linkRow} aria-label={tp.open(peerOf(l))}>
        <LinkCable peer={peerOf(l)} health={health} />
        <span className={styles.summary}>
          <span className={styles.health} data-health={health}>
            {stateWords(l)}
          </span>
          {received && <span>{`${tp.getsLabel} : ${tp.gets(received.reduce((n, r) => n + r.item_count, 0)).toLowerCase()}`}</span>}
          {grants && <span>{`${tp.givesLabel} : ${tp.gives(grants.filter((g) => g.level !== 'none').length).toLowerCase()}`}</span>}
          {owner && <span>{tp.ownedBy(owner)}</span>}
        </span>
        <ChevronRight size={18} className={styles.go} aria-hidden="true" />
      </RouterLink>
    </li>
  )
}

/* ---------- Invitations not answered yet ---------- */

function Pending({ invites }: { invites: Invite[] }) {
  const tx = t.server.links.invite
  const revoke = (id: string) =>
    federation.revokeInvite(id).then(
      () => invalidate(invitesResource),
      (e) => toast(linkError(e)),
    )
  return (
    <Group title={tx.pending(invites.length)}>
      {invites.map((i) => (
        <Row key={i.id} title={i.label || tx.createdAt(formatRelative(i.created_at))} hint={tx.expires(formatRelative(i.expires_at))}>
          <Button variant="ghost" onClick={() => revoke(i.id)} aria-label={`${tx.revoke} : ${i.label || tx.createdAt(formatRelative(i.created_at))}`}>
            {tx.revoke}
          </Button>
        </Row>
      ))}
    </Group>
  )
}

/** The meeting point (ADR 0052): for two servers neither can reach, off until an administrator turns it on. */
function Meet() {
  const tx = t.server.links.meet
  const m = useResource(meetResource).data
  const [busy, setBusy] = useState(false)
  if (!m) return null
  const on = m.feature ? m.feature.state !== 'disabled' : m.on
  const toggle = (next: boolean) => {
    setBusy(true)
    federation
      .setMeet(next)
      .then(() => invalidate(meetResource), (e) => toast(linkError(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Row
      asLabel
      title={tx.title}
      hint={tx.lead}
      below={<p className={styles.under}>{on && (m.seen || m.seen_ipv6) ? tx.seen([m.seen, m.seen_ipv6].filter(Boolean).join(tx.and)) : tx.privacy}</p>}
    >
      <Switch label={tx.switch} checked={on} disabled={busy} onChange={toggle} />
    </Row>
  )
}

/** The other accounts whose links run: their rights are what their links share. */
function AllowedAccounts() {
  const tx = t.server.links.allowed
  const kept = useResource(allowedResource).data
  const adults = (useResource(householdResource).data ?? []).filter((m) => m.role === 'adult')
  const [draft, setDraft] = useState<string[] | null>(null)
  const ids = draft ?? kept
  if (!ids || adults.length === 0) return null
  const toggle = (id: string, on: boolean) => {
    setDraft(on ? [...ids, id] : ids.filter((x) => x !== id))
    federation
      .setAllowed(id, on)
      .then(() => invalidate(allowedResource))
      .catch((e) => {
        setDraft(ids)
        toast(linkError(e))
      })
  }
  return (
    <Group title={tx.title} hint={tx.lead}>
      {adults.map((m) => (
        <Row key={m.id} title={m.display_name} asLabel>
          <Switch label={tx.may(m.display_name)} checked={ids.includes(m.id)} onChange={(on) => toggle(m.id, on)} />
        </Row>
      ))}
    </Group>
  )
}
