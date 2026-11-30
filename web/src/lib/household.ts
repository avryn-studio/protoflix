import { authApi, refreshServerSession, useMe } from './serverSession'
import type { Me } from './serverSession'
import { persisted } from './store'
import { t } from '../i18n'

/*
 * Accounts on this server: one per person, joined by invitation. Personal
 * use only (PRODUCT.md): the admin's household and close ones, near or far;
 * there is no plan, price or seat count anywhere. Each account's list,
 * history, preferences and private files are its own: the admin manages
 * rights, not what people watch.
 */

export type Role = 'admin' | 'adult' | 'child'
export type Rating = 'all' | '10' | '12' | '16' | 'none'

export type Member = {
  id: string
  name: string
  email: string
  hue: string
  role: Role
  /**
   * The person's 4-digit quick code on devices where the account is remembered
   * (server: tied to the account and device, 5 attempts, refused remotely by default).
   */
  pin: boolean
  /** Set by the admin: whether this account may use a quick code at all. */
  quickCodeAllowed: boolean
  /** Set by the admin, once the downloads module is on. */
  downloads: boolean
  /** Live TV (server accounts): the channels carry no age rating, so off by default for a child. */
  liveTv?: boolean
  /** Copies kept on a phone (server accounts): they leave the server's reach, so off by default. */
  offline?: boolean
  libraries: string[]
  maxRating: Rating
  remote: boolean
  remoteQuality: 'original' | '1080p' | '720p' | '480p'
  /** Private storage allowance, in Go. */
  quotaGb: number
  lastSeen: string
  device: string
  /** Server accounts: switched off by an admin (can no longer sign in). */
  disabled?: boolean
  /** Server accounts: the one that created the server (audit V1 § 1.1). Absent from older servers. */
  owner?: boolean
  /** Server accounts: the double authentication is on (ADR 0060). Absent from older servers. */
  secondFactor?: boolean
}

export type Invite = { id: string; label: string; role: Role; sent: string; expires: string; code: string; from: string }

/** Read when used, in the interface's language. */
export const roleLabel: Record<Role, string> = {
  get admin() {
    return t.shell.roles.admin
  },
  get adult() {
    return t.shell.roles.adult
  },
  get child() {
    return t.shell.roles.child
  },
}
export const ratingLabel: Record<Rating, string> = {
  get all() {
    return t.manage.ratings.all
  },
  get '10'() {
    return t.manage.ratings['10']
  },
  get '12'() {
    return t.manage.ratings['12']
  },
  get '16'() {
    return t.manage.ratings['16']
  },
  get none() {
    return t.manage.ratings.none
  },
}

/** Demo credentials, shown on the login screen: real ones belong to each person. */
export const DEMO_PIN = '1234'
export const DEMO_PASSWORD = 'protoflix'

const allLibraries = ['lib_films', 'lib_series', 'lib_musique', 'lib_perso']

const initial = {
  members: [
    { id: 'p1', name: 'Camille', email: 'camille@maison.local', hue: '#e0645a', role: 'admin', pin: true, quickCodeAllowed: true, downloads: true, libraries: allLibraries, maxRating: 'none', remote: true, remoteQuality: '1080p', quotaGb: 500, lastSeen: 'Maintenant', device: 'Ce navigateur' }, // i18n-ignore: demo data
    { id: 'p2', name: 'Hugo', email: 'hugo@maison.local', hue: '#4f9dff', role: 'adult', pin: false, quickCodeAllowed: true, downloads: true, libraries: ['lib_films', 'lib_series', 'lib_musique'], maxRating: 'none', remote: true, remoteQuality: '1080p', quotaGb: 200, lastSeen: 'Il y a 3 h', device: 'TV du salon' }, // i18n-ignore: demo data
    { id: 'p3', name: 'Inès', email: 'ines.durand@exemple.fr', hue: '#17b8a6', role: 'adult', pin: false, quickCodeAllowed: true, downloads: false, libraries: allLibraries, maxRating: 'none', remote: true, remoteQuality: '720p', quotaGb: 200, lastSeen: 'Hier', device: 'Lyon · navigateur' }, // i18n-ignore: demo data
    { id: 'p4', name: 'Léo', email: 'leo@maison.local', hue: '#f2a93b', role: 'child', pin: true, quickCodeAllowed: true, downloads: false, libraries: ['lib_films', 'lib_series'], maxRating: '10', remote: false, remoteQuality: '720p', quotaGb: 20, lastSeen: 'Dimanche', device: 'TV du salon' }, // i18n-ignore: demo data
  ] as Member[],
  invites: [{ id: 'i1', label: 'Lucie (sœur)', role: 'adult', sent: 'Il y a 2 j', expires: 'Expire dans 5 j', code: 'k7f3q9', from: 'Camille' }] as Invite[], // i18n-ignore: demo data
}

export const household = persisted('protoflix.accounts.v2', initial) // i18n-ignore: storage key

/** Server modules the admin switches on (downloads are off by default). */
export type Debrid = {
  /** Mega-Debrid account linked by the admin (the API token stays on the server). */
  connected: boolean
  account: string
  premiumUntil: string
  /** Magnets and .torrent go through Mega-Debrid: the server never joins the P2P network. */
  torrents: boolean
  /** File-host links are unlocked by Mega-Debrid before the direct download. */
  hosters: boolean
}

export const modules = persisted('protoflix.modules.v2', { // i18n-ignore: storage key
  downloads: true,
  torrents: true,
  seeding: false,
  debrid: { connected: true, account: 'camille', premiumUntil: '12 mars 2027', torrents: true, hosters: true } as Debrid,
  /** Global speed cap in Mo/s (0: none). */
  limit: 0,
  /** Seeding stops at this upload ratio (0: no limit) or after this many hours (0: no limit). */
  seedRatio: 2,
  seedHours: 0,
  /** Incoming BitTorrent port: better connectivity, but a port opened on the network. */
  incomingPort: false,
})
export const useModules = () => modules.use()

/** Who is signed in on this browser (null: signed out, the login screen shows). */
export const session = persisted<{ id: string | null }>('protoflix.session', { id: 'p1' }) // i18n-ignore: storage key

/**
 * Accounts already signed in on this device: offered on the login screen.
 * Demo stand-in: the server is the source of truth (GET /devices/current/accounts).
 */
// i18n-ignore: storage key
export const device = persisted<{ remembered: string[] }>('protoflix.device', { remembered: ['p1', 'p2', 'p4'] })

export const useHousehold = () => household.use()
export const useSession = () => session.use()
export const useDevice = () => device.use()

/** A server account in the shape the screens use. */
export function memberFromServer(me: Me): Member {
  const p = me.policy
  return {
    id: me.id,
    name: me.display_name,
    email: me.email,
    hue: me.color,
    role: me.role,
    pin: me.has_quick_code,
    quickCodeAllowed: p.quick_code_allowed,
    downloads: p.downloads_allowed,
    libraries: p.all_libraries ? allLibraries : (p.library_ids ?? []),
    maxRating: p.age_limit,
    remote: p.remote_access,
    remoteQuality: p.remote_max_quality === '2160p' ? 'original' : p.remote_max_quality,
    quotaGb: Math.round(p.private_quota_bytes / 1e9),
    lastSeen: t.shell.member.now,
    device: t.shell.member.thisBrowser,
  }
}

/** Who uses the app: the server account when a server answers, else the demo account of this browser. */
export function useCurrentMember(): Member {
  const { members } = household.use()
  const { id } = session.use()
  const me = useMe()
  if (me) return memberFromServer(me)
  return members.find((m) => m.id === id) ?? members[0]
}

export function signIn(id: string) {
  session.set({ id })
  device.set((d) => ({ remembered: d.remembered.includes(id) ? d.remembered : [...d.remembered, id] }))
}
/**
 * Signs out. On a server the account is locked and stays remembered on this
 * device (forget: removed from it); in the demo, the local session closes.
 */
export async function signOut(forget = false) {
  const signedInOnServer = await refreshServerSession().then((s) => s.state === 'signed_in')
  if (signedInOnServer) {
    await authApi.logout(forget).catch(() => {})
    await refreshServerSession()
    return
  }
  const id = session.get().id
  if (forget && id) forgetOnDevice(id)
  session.set({ id: null })
}
export const forgetOnDevice = (id: string) => device.set((d) => ({ remembered: d.remembered.filter((x) => x !== id) }))

export const updateMember = (id: string, patch: Partial<Member>) =>
  household.set((h) => ({ ...h, members: h.members.map((m) => (m.id === id ? { ...m, ...patch } : m)) }))

export const removeMember = (id: string) => household.set((h) => ({ ...h, members: h.members.filter((m) => m.id !== id) }))

export function addInvite(label: string, role: Role, from: string): Invite {
  const code = Math.random().toString(36).slice(2, 8)
  const invite = { id: `i${code}`, label, role, sent: t.manage.accounts.justNow, expires: t.manage.accounts.expiresIn(7), code, from }
  household.set((h) => ({ ...h, invites: [invite, ...h.invites] }))
  return invite
}

export const inviteLink = (code: string) => `${window.location.origin}/invitation/${code}`

export const revokeInvite = (id: string) => household.set((h) => ({ ...h, invites: h.invites.filter((i) => i.id !== id) }))

/** Accepting an invitation creates the account and signs it in. */
export function acceptInvite(code: string, name: string, email: string, hue: string): string | null {
  const invite = household.get().invites.find((i) => i.code === code)
  if (!invite) return null
  const id = `p${Date.now().toString(36)}`
  const child = invite.role === 'child'
  household.set((h) => ({
    members: [
      ...h.members,
      {
        id,
        name,
        email,
        hue,
        role: invite.role,
        pin: false,
        quickCodeAllowed: true,
        downloads: false,
        libraries: child ? ['lib_films', 'lib_series'] : allLibraries,
        maxRating: child ? '10' : 'none',
        remote: !child,
        remoteQuality: '1080p',
        quotaGb: child ? 20 : 200,
        lastSeen: t.shell.member.now,
        device: t.shell.member.thisBrowser,
      },
    ],
    invites: h.invites.filter((i) => i.code !== code),
  }))
  signIn(id)
  return id
}

export const hues = ['#e0645a', '#f2a93b', '#d9c24a', '#3fbf7f', '#17b8a6', '#4f9dff', '#7c6cf0', '#d66bc4']
