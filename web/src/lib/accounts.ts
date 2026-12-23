import { useCallback, useEffect, useState } from 'react'
import { api } from './api'
import type { Invite, Member, Rating, Role } from './household'
import { device, refreshServerSession, useServerSession } from './serverSession'
import type { MePolicy } from './serverSession'
import { errorText } from '../api/errors'
import { formatRelative, t } from '../i18n'

/*
 * Accounts on the real server (identity API, ADR 0009): my account, my
 * devices, and for admins every account, their rights and invitations.
 * Screens keep their demo data when no server answers.
 */

export type ServerDevice = {
  id: string
  name: string
  client: string
  current: boolean
  last_seen_at: string
  network: 'local' | 'remote'
}

type AccountAdminView = {
  id: string
  email: string
  display_name: string
  color: string
  role: Role
  state: 'active' | 'disabled'
  last_active_at: string | null
  last_device_name: string | null
  device_count: number
  private_usage_bytes: number
  private_quota_bytes: number
  /** The account that created the server: only it may change another administrator's account. */
  owner?: boolean
  /** The double authentication is on for this account (ADR 0060). */
  second_factor?: boolean
}

type InvitationView = {
  id: string
  code?: string
  url?: string
  role: Role
  note?: string
  expires_at: string
  accepted_at: string | null
}

type LibraryRef = { id: string; name: string; kind: 'movies' | 'series' | 'music' | 'books' | 'personal' | 'private' }



/* ---------- Me ---------- */

export const meApi = {
  update: (body: { display_name?: string; color?: string; locale?: string }) =>
    api('/api/v1/me', { method: 'PATCH', body }).then(() => refreshServerSession()),
  password: (current_password: string, new_password: string) => api<void>('/api/v1/me/password', { method: 'PUT', body: { current_password, new_password } }),
  setQuickCode: (code: string) => api<void>('/api/v1/me/quick-code', { method: 'PUT', body: { code } }).then(() => refreshServerSession()),
  clearQuickCode: () => api<void>('/api/v1/me/quick-code', { method: 'DELETE' }).then(() => refreshServerSession()),
  devices: () => api<ServerDevice[]>('/api/v1/me/devices'),
  revokeDevice: (id: string) => api<void>(`/api/v1/me/devices/${encodeURIComponent(id)}`, { method: 'DELETE' }),
}

/* ---------- A copy of one's data (audit V1, 7.6) ---------- */

export type ExportState = {
  state: 'none' | 'preparing' | 'ready' | 'failed'
  size?: number
  ready_at?: string
  expires_at?: string
  reason?: 'no_room' | 'error'
}

export const exportApi = {
  status: () => api<ExportState>('/api/v1/me/export'),
  start: (password: string) => api<ExportState>('/api/v1/me/export', { method: 'POST', body: { password } }),
  // i18n-ignore: an API path
  archiveUrl: '/api/v1/me/export/archive',
}

/* ---------- Double authentication (ADR 0060) ---------- */

type RecoveryCodesView = { recovery_codes: string[] }

export const secondFactorApi = {
  /** A new secret for the app, not yet on: a first right code turns it on. */
  start: (password: string) => api<{ secret: string; otpauth_uri: string }>('/api/v1/me/second-factor', { method: 'POST', body: { password } }),
  confirm: (code: string) => api<RecoveryCodesView>('/api/v1/me/second-factor/confirm', { method: 'POST', body: { code } }),
  newCodes: (password: string) => api<RecoveryCodesView>('/api/v1/me/second-factor/recovery-codes', { method: 'POST', body: { password } }),
  disable: (password: string) => api<void>('/api/v1/me/second-factor/disable', { method: 'POST', body: { password } }),
  /** An administrator's, for a member who lost their phone and their recovery codes. */
  removeOf: (accountId: string) => api<void>(`/api/v1/accounts/${encodeURIComponent(accountId)}/second-factor`, { method: 'DELETE' }),
}

/* ---------- A forgotten password (ADR 0056) ---------- */

export type PasswordResetInfo = { email: string; display_name: string; color: string; expires_at: string }
export type PasswordResetCode = { code: string; path: string; expires_at: string }

export const passwordResetApi = {
  lookup: (code: string) => api<PasswordResetInfo>('/api/v1/auth/password-resets/lookup', { method: 'POST', body: { code } }),
  redeem: (code: string, password: string) =>
    api('/api/v1/auth/password-resets/redeem', { method: 'POST', body: { code, password, device: device(), session_mode: 'cookie' } }),
  /** An administrator's: a code for a member, to give them. A new one replaces the last. */
  create: (accountId: string, password?: string) =>
    api<PasswordResetCode>(`/api/v1/accounts/${encodeURIComponent(accountId)}/password-resets`, { method: 'POST', ...(password ? { body: { password } } : {}) }),
}

/* ---------- Invitations (public side) ---------- */

export type InvitationInfo = { server_name: string; role: Role; expires_at: string; welcome?: { public_url: string; message: string } | null }

export const invitationApi = {
  lookup: (code: string) => api<InvitationInfo>(`/api/v1/invitations/by-code/${encodeURIComponent(code)}`),
  accept: (code: string, a: { display_name: string; email: string; password: string; color: string }) =>
    api(`/api/v1/invitations/by-code/${encodeURIComponent(code)}/accept`, {
      method: 'POST',
      // No locale: the account takes the server's default language, and changes it from its own page.
      body: { ...a, device: device(), session_mode: 'cookie' },
    }),
}

/* ---------- Admin ---------- */

/** "à l’instant", "il y a 3 heures", "hier"… ("jamais" without a date). */
export function ago(iso: string | null | undefined): string {
  return formatRelative(iso)
}

const GB = 1e9

function toMember(a: AccountAdminView, p: MePolicy, libs: LibraryRef[]): Member {
  return {
    id: a.id,
    name: a.display_name,
    email: a.email,
    hue: a.color,
    role: a.role,
    pin: false, // the quick code is the person's own, per device: not shown to the admin
    quickCodeAllowed: p.quick_code_allowed,
    downloads: p.downloads_allowed,
    liveTv: p.live_tv_allowed,
    offline: p.offline_allowed,
    libraries: p.all_libraries ? libs.map((l) => l.id) : (p.library_ids ?? []),
    maxRating: p.age_limit as Rating,
    remote: p.remote_access,
    remoteQuality: p.remote_max_quality === '2160p' ? 'original' : p.remote_max_quality,
    quotaGb: Math.round(p.private_quota_bytes / GB),
    lastSeen: ago(a.last_active_at),
    device: a.last_device_name ?? (a.device_count ? t.manage.accounts.devices(a.device_count) : t.manage.accounts.noDevice),
    disabled: a.state === 'disabled',
    ...(a.owner !== undefined ? { owner: a.owner } : {}),
    ...(a.second_factor !== undefined ? { secondFactor: a.second_factor } : {}),
  }
}

/** The policy a member's fields describe (all libraries when every one is ticked). */
function toPolicy(m: Member, base: MePolicy, libs: LibraryRef[]): MePolicy {
  const all = libs.length > 0 && libs.every((l) => m.libraries.includes(l.id))
  return {
    ...base,
    all_libraries: all,
    library_ids: all ? [] : m.libraries,
    age_limit: m.maxRating,
    remote_access: m.remote,
    remote_max_quality: m.remoteQuality,
    quick_code_allowed: m.quickCodeAllowed,
    private_quota_bytes: Math.round(m.quotaGb * GB),
    downloads_allowed: m.downloads,
    ...(m.liveTv !== undefined ? { live_tv_allowed: m.liveTv } : {}),
    ...(m.offline !== undefined ? { offline_allowed: m.offline } : {}),
  }
}

const expires = (iso: string) => {
  const days = Math.ceil((Date.parse(iso) - Date.now()) / 86400000)
  return days <= 0 ? t.manage.accounts.expiresToday : t.manage.accounts.expiresIn(days)
}

export type AdminAccounts = {
  members: Member[]
  invites: Invite[]
  libraries: LibraryRef[]
  error: string
  update: (id: string, patch: Partial<Member>) => void
  /** Makes somebody an administrator, with the caller's own password. */
  promote: (id: string, password: string) => Promise<void>
  setDisabled: (id: string, disabled: boolean) => void
  /** Creates an invitation; resolves with its link (shown once by the server). */
  invite: (label: string, role: Role) => Promise<string>
  revoke: (id: string) => void
  /** Takes the double authentication off a member who lost their phone (ADR 0060). */
  removeSecondFactor: (id: string) => void
  /** Links of invitations created during this visit (the server shows them once). */
  links: Record<string, string>
}

/**
 * Whether this account may be changed from here: another administrator's
 * only by the server's owner (audit V1 § 1.1). A server that does not say
 * who the owner is leaves it to its own refusal.
 */
export function lockedFor(m: Member, meId: string, members: Member[]): boolean {
  if (m.id === meId || m.role !== 'admin') return false
  if (!members.some((x) => x.owner !== undefined)) return false
  return !members.find((x) => x.id === meId)?.owner
}

/** Every account for the admin; null without a server (the page keeps its demo). */
export function useAdminAccounts(): AdminAccounts | null {
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  const [data, setData] = useState<{ accounts: AccountAdminView[]; policies: Record<string, MePolicy>; invitations: InvitationView[]; libraries: LibraryRef[] } | null>(null)
  const [error, setError] = useState('')
  const [links, setLinks] = useState<Record<string, string>>({})

  const load = useCallback(async () => {
    const [accounts, invitations, libraries] = await Promise.all([
      api<AccountAdminView[]>('/api/v1/accounts'),
      api<{ items: InvitationView[] }>('/api/v1/invitations').then((p) => p.items),
      api<LibraryRef[]>('/api/v1/libraries').catch(() => [] as LibraryRef[]),
    ])
    const entries = await Promise.all(accounts.map((a) => api<MePolicy>(`/api/v1/accounts/${a.id}/policy`).then((p) => [a.id, p] as const)))
    setData({ accounts, policies: Object.fromEntries(entries), invitations, libraries: libraries.filter((l) => l.kind !== 'private') })
  }, [])

  useEffect(() => {
    if (!admin) return
    // Asynchronous: the state is set once the server answers.
    void Promise.resolve()
      .then(load)
      .catch((e) => setError(errorText(e, 'accounts')))
  }, [admin, load])

  if (!admin || !data) return null

  const run = (p: Promise<unknown>) => {
    setError('')
    p.then(load).catch((e) => {
      setError(errorText(e, 'accounts'))
      void load()
    })
  }

  const members = data.accounts.map((a) => toMember(a, data.policies[a.id], data.libraries))
  return {
    members,
    libraries: data.libraries,
    invites: data.invitations
      .filter((i) => !i.accepted_at)
      .map((i) => ({ id: i.id, label: i.note || t.manage.accounts.invitation, role: i.role, sent: '', expires: expires(i.expires_at), code: '', from: '' })),
    error,
    links,
    update: (id, patch) => {
      const m = members.find((x) => x.id === id)
      if (!m) return
      const next = { ...m, ...patch }
      const calls: Promise<unknown>[] = []
      if (patch.role && patch.role !== m.role) calls.push(api(`/api/v1/accounts/${id}`, { method: 'PATCH', body: { role: patch.role } }))
      const policyKeys: (keyof Member)[] = ['libraries', 'maxRating', 'remote', 'remoteQuality', 'quotaGb', 'quickCodeAllowed', 'downloads', 'liveTv', 'offline']
      if (policyKeys.some((k) => k in patch)) {
        const policy = toPolicy(next, data.policies[id], data.libraries)
        // Shown at once; the server's answer replaces it.
        setData((d) => d && { ...d, policies: { ...d.policies, [id]: policy } })
        calls.push(api(`/api/v1/accounts/${id}/policy`, { method: 'PUT', body: policy }))
      }
      run(Promise.all(calls))
    },
    promote: async (id, password) => {
      setError('')
      await api(`/api/v1/accounts/${id}`, { method: 'PATCH', body: { role: 'admin', password } })
      await load().catch((e) => setError(errorText(e, 'accounts')))
    },
    setDisabled: (id, disabled) => run(api(`/api/v1/accounts/${id}`, { method: 'PATCH', body: { state: disabled ? 'disabled' : 'active' } })),
    invite: async (label, role) => {
      setError('')
      try {
        const inv = await api<InvitationView>('/api/v1/invitations', { method: 'POST', body: { role, note: label.slice(0, 120) } })
        const link = `${window.location.origin}${inv.url ?? `/invitation/${inv.code}`}`
        setLinks((l) => ({ ...l, [inv.id]: link }))
        await load()
        return link
      } catch (e) {
        setError(errorText(e, 'accounts'))
        throw e
      }
    },
    revoke: (id) => run(api(`/api/v1/invitations/${encodeURIComponent(id)}`, { method: 'DELETE' })),
    removeSecondFactor: (id) => run(secondFactorApi.removeOf(id)),
  }
}
