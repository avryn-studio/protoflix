/*
 * Links between ProtoFlix servers (ADR 0050): invitations, links, what this
 * server shares on each, what each brings, copies.
 */
import { useEffect, useState } from 'react'
import { api } from './api'
import type { ApiItem } from './library'

export type Level = 'none' | 'view' | 'play' | 'copy'

export type AddressReach = { address: string; scope: 'local' | 'vpn' | 'public'; verified: boolean; public_set: boolean }

/** What the server can tell of how another reaches it: internet (checked), internet_unverified, local (this network or a VPN). */
export type Reach = { from: 'internet' | 'internet_unverified' | 'local'; addresses: AddressReach[]; in_container?: boolean }

export type FederationInfo = { may_link: boolean; fingerprint: string; reach?: Reach }

export type Invite = { id: string; label: string; expires_at: string; used_at: string | null; link_id: string | null; created_at: string }

export type Link = {
  id: string
  mine: boolean
  owner_id: string
  peer_name: string
  peer_account: string
  peer_fingerprint: string
  addresses: string[]
  label: string
  state: 'active' | 'suspended' | 'revoked_by_peer'
  max_streams: number
  max_mbps: number
  /** How this server reached the other last, since it started (ADR 0050). */
  route: { via: '' | 'direct' | 'reverse' | 'punched';address: string; at: string | null; failed_at: string | null; back: boolean }
  transcode_allowed: boolean
  synced_at: string | null
  sync_error: string
  last_seen_at: string | null
  /** Silent both ways for three days: reported once to the link's account (links v2). */
  dead: boolean
  created_at: string
}

export type Grant = { scope: 'library' | 'item'; target_id: string; level: Level }

export type Received = { library_id: string; name: string; kind: 'movies' | 'series'; level: Level; item_count: number }

export type Copy = {
  id: string
  link_id: string
  title: string
  library_id: string
  state: 'queued' | 'running' | 'done' | 'failed' | 'refused'
  bytes_done: number
  bytes_total: number
  error: string
  created_at: string
  updated_at: string
}

export type Member = { id: string; display_name: string; role: 'admin' | 'adult' | 'child' }

export type ItemSource = { linked: false } | { linked: true; link_id: string; peer_name: string; peer_account: string; level: Level; can_copy: boolean }

const base = '/api/v1/federation'

/** The meeting point of linked servers (ADR 0052): off by default, administrators only. */
export type Meet = { on: boolean; seen?: string; seen_ipv6?: string; seen_at?: string; feature?: { state: string } }

export const federation = {
  info: () => api<FederationInfo>(base),
  meet: () => api<Meet>(`${base}/meet`),
  setMeet: (enabled: boolean) => api<Meet>(`${base}/meet`, { method: 'PATCH', body: { enabled } }),
  invites: () => api<Invite[]>(`${base}/invites`),
  invite: (label: string, addresses: string[] = []) =>
    api<{ invite: Invite; code: string; reach: Reach }>(`${base}/invites`, { method: 'POST', body: { label, addresses } }),
  revokeInvite: (id: string) => api<void>(`${base}/invites/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  links: () => api<Link[]>(`${base}/links`),
  accept: (code: string, label: string) => api<Link>(`${base}/links`, { method: 'POST', body: { code, label } }),
  update: (id: string, body: Partial<{ label: string; suspended: boolean; max_streams: number; max_mbps: number; transcode_allowed: boolean }>) =>
    api<Link>(`${base}/links/${encodeURIComponent(id)}`, { method: 'PATCH', body }),
  remove: (id: string) => api<void>(`${base}/links/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  sync: (id: string) => api<Link>(`${base}/links/${encodeURIComponent(id)}/sync`, { method: 'POST' }),
  grants: (id: string) => api<Grant[]>(`${base}/links/${encodeURIComponent(id)}/grants`),
  putGrants: (id: string, grants: Grant[]) => api<Grant[]>(`${base}/links/${encodeURIComponent(id)}/grants`, { method: 'PUT', body: grants }),
  received: (id: string) => api<Received[]>(`${base}/links/${encodeURIComponent(id)}/received`),
  copies: (id: string) => api<Copy[]>(`${base}/links/${encodeURIComponent(id)}/copies`),
  myCopies: () => api<Copy[]>(`${base}/copies`),
  copy: (itemId: string, libraryId: string) => api<Copy>(`${base}/copies`, { method: 'POST', body: { item_id: itemId, library_id: libraryId } }),
  household: () => api<Member[]>(`${base}/household`),
  viewers: (id: string) => api<{ account_ids: string[] }>(`${base}/links/${encodeURIComponent(id)}/viewers`),
  putViewers: (id: string, accountIds: string[]) =>
    api<{ account_ids: string[] }>(`${base}/links/${encodeURIComponent(id)}/viewers`, { method: 'PUT', body: { account_ids: accountIds } }),
  allowed: () => api<{ account_ids: string[] }>('/api/v1/admin/federation/accounts'),
  setAllowed: (accountId: string, on: boolean) =>
    api<void>(`/api/v1/admin/federation/accounts/${encodeURIComponent(accountId)}`, { method: on ? 'PUT' : 'DELETE' }),
  source: (itemId: string) => api<ItemSource>(`${base}/items/${encodeURIComponent(itemId)}`),
  receivedItems: (libraryId: string) =>
    // i18n-ignore: API path
    api<{ items: ApiItem[]; next_cursor: string | null }>(`/api/v1/items?library_id=${encodeURIComponent(libraryId)}&limit=200&sort=title_asc`),
}

/** The level of a library on a link: what is set for it, else nothing. */
export function libraryLevel(grants: Grant[], libraryId: string): Level {
  return grants.find((g) => g.scope === 'library' && g.target_id === libraryId)?.level ?? 'none'
}

/** grants with one target set to a level ('none' on a library removes it). */
export function withLevel(grants: Grant[], scope: Grant['scope'], target: string, level: Level | null): Grant[] {
  const rest = grants.filter((g) => !(g.scope === scope && g.target_id === target))
  if (level === null || (scope === 'library' && level === 'none')) return rest
  return [...rest, { scope, target_id: target, level }]
}

/** Whether a title comes from a linked server (ADR 0050); null while unknown. */
// One question per title for the parts of a page that ask it together.
const asked = new Map<string, Promise<ItemSource>>()
function sourceOf(itemId: string) {
  let q = asked.get(itemId)
  if (!q) {
    q = federation.source(itemId)
    asked.set(itemId, q)
    window.setTimeout(() => asked.delete(itemId), 30_000)
  }
  return q
}

export function useItemSource(itemId: string | undefined) {
  const [source, setSource] = useState<{ id: string; src: ItemSource } | null>(null)
  useEffect(() => {
    if (!itemId) return
    let live = true
    sourceOf(itemId).then(
      (src) => live && setSource({ id: itemId, src }),
      () => undefined,
    )
    return () => {
      live = false
    }
  }, [itemId])
  return source && source.id === itemId ? source.src : null
}
