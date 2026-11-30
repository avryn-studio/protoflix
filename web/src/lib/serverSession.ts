import { useSyncExternalStore } from 'react'
import { resetStore, setStreamEnabled } from '../api/store'
import { followAccount } from './accountTraces'
import { api, ApiError, onUnauthenticated } from './api'
import { t } from '../i18n'

/*
 * The one session of this browser: the ProtoFlix server's (ADR 0009). The
 * account you sign in with is the account you watch with and, if it is an
 * admin, the account that manages the server. There is no second login.
 *
 * - "checking": the first answer is not in yet (nothing is decided).
 * - "absent": no server answers (front-end alone): the app runs on its demo
 *   accounts, stored in this browser.
 * - "signed_out": a server answers and this browser has no open session:
 *   the login screen shows the accounts remembered on this device.
 * - "signed_in": every call acts on the real server as this account.
 */

export type MePolicy = {
  all_libraries: boolean
  library_ids?: string[]
  age_limit: 'all' | '10' | '12' | '16' | 'none'
  remote_access: boolean
  remote_max_quality: 'original' | '2160p' | '1080p' | '720p' | '480p'
  quick_code_allowed: boolean
  quick_code_remote?: boolean
  private_quota_bytes: number
  downloads_allowed: boolean
  /** Live TV for this account: the channels carry no age rating, so off by default for a child. */
  live_tv_allowed?: boolean
  /** May keep copies on a phone, to watch without a network. */
  offline_allowed?: boolean
}

export type Me = {
  id: string
  email: string
  display_name: string
  color: string
  role: 'admin' | 'adult' | 'child'
  locale: string
  policy: MePolicy
  /** An admin whose session opened with a quick code: the admin rights come back with the password. */
  admin_password_required?: boolean
  private_usage_bytes?: number
  has_quick_code: boolean
  /** The double authentication is on (ADR 0060): a password sign-in also asks for a code. Absent from older servers. */
  second_factor?: boolean
}

export type ServerSession = { state: 'checking' } | { state: 'absent' } | { state: 'signed_out' } | { state: 'signed_in'; me: Me }

let current: ServerSession = { state: 'checking' }
const listeners = new Set<() => void>()
const set = (s: ServerSession) => {
  const before = current.state === 'signed_in' ? current.me.id : null
  current = s
  const after = s.state === 'signed_in' ? s.me.id : null
  // Signed in again: a sign-out asked for earlier is over.
  if (after !== null) leaving = false
  // The data layer follows the account: the stream runs only when signed in,
  // and nothing read for one account may show to another.
  setStreamEnabled(after !== null)
  // What the browser kept belongs to one account: another one, or a sign-out, erases it (audit V1, zone 7).
  // Not while the session is still being read at start: that is not a sign-out.
  const erased = (after !== null || before !== null) && followAccount(after)
  // Another account, or the first one after a reload whose kept data was someone else's: nothing read before shows.
  if ((before !== after && before !== null) || (erased && before === null)) resetStore()
  listeners.forEach((l) => l())
}

/**
 * The session ended while the app was in use (a 401 while signed in): the sign-in
 * screen says so, and leads back to where the person was.
 */
let ended: string | null = null
export const sessionEndedAt = () => ended
export const forgetSessionEnd = () => {
  ended = null
  leaving = false
}
let checking = false
/** A sign-out asked for here: the refusals that follow it are not a session that ended. */
let leaving = false
onUnauthenticated(() => {
  if (current.state !== 'signed_in' || checking || leaving) return
  checking = true
  // Asked again rather than assumed: one refused call is not always the session's end.
  void refreshServerSession().then((s) => {
    checking = false
    if (s.state === 'signed_out') {
      ended = window.location.pathname + window.location.search
      listeners.forEach((l) => l())
    }
  })
})

let started = false
/** Asks the server who this browser is; resolves once the state is known. */
/** The session now, outside React (the error reporter). */
export const serverSessionNow = (): ServerSession => current

export function refreshServerSession(): Promise<ServerSession> {
  started = true
  return api<Me>('/api/v1/me')
    .then((me) => ({ state: 'signed_in', me }) as ServerSession)
    .catch(async (e) => {
      if (e instanceof ApiError && (e.status === 401 || e.status === 403)) return { state: 'signed_out' } as ServerSession
      // /me failed otherwise: is there a server at all?
      try {
        await api('/api/v1/server/info')
        return { state: 'signed_out' } as ServerSession
      } catch {
        return { state: 'absent' } as ServerSession
      }
    })
    .then((s) => {
      set(s)
      return s
    })
}

export function useServerSession(): ServerSession {
  if (!started) refreshServerSession()
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => current,
  )
}

/** The signed-in server account, or null (demo or signed out). */
export const useMe = () => {
  const s = useServerSession()
  return s.state === 'signed_in' ? s.me : null
}

/* ---------- Calls of the login screen ---------- */

export type RememberedAccount = {
  account_id: string
  display_name: string
  color?: string
  role?: 'admin' | 'adult' | 'child'
  unlock_methods: ('password' | 'quick_code')[]
  locked: boolean
}

export type ServerInfo = { name?: string; version: string; setup_required?: boolean; default_locale?: string }

export const device = () => ({
  name: /Firefox/.test(navigator.userAgent) ? 'Firefox' : /Edg\//.test(navigator.userAgent) ? 'Edge' : /Chrome/.test(navigator.userAgent) ? 'Chrome' : t.auth.deviceFallback,
  client: 'protoflix-web',
})

export const authApi = {
  info: () => api<ServerInfo>('/api/v1/server/info'),
  remembered: () => api<RememberedAccount[]>('/api/v1/devices/current/accounts'),
  unlock: (accountId: string, method: 'password' | 'quick_code', secret: string) =>
    api(`/api/v1/devices/current/accounts/${encodeURIComponent(accountId)}/unlock`, { method: 'POST', body: { method, secret, session_mode: 'cookie' } }),
  login: (email: string, password: string) => api('/api/v1/auth/login', { method: 'POST', body: { email, password, device: device(), session_mode: 'cookie' } }),
  setup: (a: { setup_token: string; email: string; password: string; display_name: string; color: string; locale: string; server_name?: string }) =>
    api('/api/v1/setup', { method: 'POST', body: { ...a, device: device(), session_mode: 'cookie' } }),
  /** Ends a password sign-in that asked for a second factor (ADR 0060): the app's code, or a recovery code. */
  secondFactor: (challenge: string, code: string) => api('/api/v1/auth/second-factor', { method: 'POST', body: { challenge, code, session_mode: 'cookie' } }),
  forget: (accountId: string) => api<void>(`/api/v1/devices/current/accounts/${encodeURIComponent(accountId)}`, { method: 'DELETE' }),
  /** Gives an admin opened by quick code their admin rights back, until the next lock. */
  confirmPassword: (password: string) => api<void>('/api/v1/auth/confirm-password', { method: 'POST', body: { password } }),
  /** Locks the session (the account stays remembered on this device) or forgets it. */
  logout: (forget = false) => {
    leaving = true
    return api<void>(`/api/v1/auth/logout${forget ? '?forget=true' : ''}`, { method: 'POST' })
  },
}
