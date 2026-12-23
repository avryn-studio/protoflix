import { invalidate, resource } from '../../../api/store'
import { federation } from '../../../lib/federation'
import type { Copy, FederationInfo, Grant, Invite, Link, Meet, Member, Received } from '../../../lib/federation'

/*
 * What the console reads of the links between servers (ADR 0050). No event
 * says they changed: the list is read again every 30 s while shown.
 */

export const linksResource = resource<[], Link[]>({ name: 'links', fetch: () => federation.links(), fresh: 10_000, poll: 30_000 })
export const linkInfoResource = resource<[], FederationInfo>({ name: 'link-info', fetch: () => federation.info(), fresh: 60_000 })
export const invitesResource = resource<[], Invite[]>({ name: 'link-invites', fetch: () => federation.invites(), fresh: 10_000, poll: 30_000 })
export const meetResource = resource<[], Meet>({ name: 'link-meet', fetch: () => federation.meet(), fresh: 30_000 })
export const householdResource = resource<[], Member[]>({ name: 'link-household', fetch: () => federation.household(), fresh: 60_000 })
export const allowedResource = resource<[], string[]>({ name: 'link-allowed', fetch: () => federation.allowed().then((v) => v.account_ids), fresh: 30_000 })
export const grantsResource = resource<[string], Grant[]>({ name: 'link-grants', fetch: ([id]) => federation.grants(id), fresh: 30_000 })
export const receivedResource = resource<[string], Received[]>({ name: 'link-received', fetch: ([id]) => federation.received(id), fresh: 30_000 })
export const viewersResource = resource<[string], string[]>({ name: 'link-viewers', fetch: ([id]) => federation.viewers(id).then((v) => v.account_ids), fresh: 30_000 })
export const linkCopiesResource = resource<[string], Copy[]>({ name: 'link-copies', fetch: ([id]) => federation.copies(id), fresh: 1_000 })

/** After an invitation, an answer, a reading or a removal: everything a link shows. */
export function refreshLinks() {
  for (const r of [linksResource, invitesResource, receivedResource, grantsResource]) invalidate(r)
}

/** The other server, by the name given here first. */
export const peerOf = (l: Pick<Link, 'label' | 'peer_name'>) => l.label || l.peer_name

export type LinkHealth = 'ok' | 'down' | 'dead' | 'revoked' | 'suspended'

/** Where a link stands: undone by the other, suspended here, silent for days, not answering now, or well. */
export function healthOf(l: Link): LinkHealth {
  if (l.state === 'revoked_by_peer') return 'revoked'
  if (l.state === 'suspended') return 'suspended'
  if (l.dead) return 'dead'
  const { at, failed_at: failed } = l.route
  if (failed && (!at || Date.parse(failed) > Date.parse(at))) return 'down'
  return 'ok'
}
