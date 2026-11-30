import { resource } from '../../api/store'
import { api } from '../../lib/api'
import type { ServerDevice } from '../../lib/accounts'

/*
 * The administrator's first steps, after the server is installed: what makes it
 * useful to the household. Each step is done by what the server reports, never
 * by a box ticked here; the optional ones (an online service, other people) can
 * also be set aside. The list goes away once everything is done or set aside,
 * or when the administrator hides it.
 */

export type StepId = 'account' | 'library' | 'metadata' | 'device' | 'people'

/** done: the server sees it; skipped: an optional step set aside here, until it is done. */
export type Step = { id: StepId; done: boolean; skipped: boolean; optional: boolean; to: string; alt?: string }

/** What the server says, read once for the list. */
export type SetupFacts = {
  /** Shared libraries (an account's own « Ma bibliothèque » does not count). */
  libraries: number
  /** TMDB's state, as the metadata sources say it; null when not read. */
  tmdb: string | null
  /** The clients this account is signed in on. */
  clients: string[]
  accounts: number
  invitations: number
}

/** The web client's own name in the device list: a device that is not it is a TV or a phone. */
const WEB = 'protoflix-web' // i18n-ignore: client id

// i18n-ignore: routes
const ROUTES: Record<StepId, string> = {
  account: '/compte',
  library: '/admin/bibliotheques',
  metadata: '/admin/bibliotheques#sources-metadonnees',
  device: '/appareil',
  people: '/admin/utilisateurs',
}
/** A phone signs in from the account page, by its QR code. */
const PHONE = '/compte#telephone' // i18n-ignore: route

/** What is left: neither done nor set aside. */
export const stepsLeft = (steps: Step[]) => steps.filter((s) => !s.done && !s.skipped).length

export function firstSteps(f: SetupFacts, skipped: readonly StepId[] = []): Step[] {
  const step = (id: StepId, done: boolean, optional = false): Step => ({ id, done, skipped: !done && optional && skipped.includes(id), optional, to: ROUTES[id] })
  return [
    step('account', true),
    step('library', f.libraries > 0),
    step('metadata', f.tmdb === 'enabled', true),
    { ...step('device', f.clients.some((c) => c !== WEB), true), alt: PHONE },
    step('people', f.accounts > 1 || f.invitations > 0, true),
  ]
}

/** The facts the list reads besides the libraries and the metadata sources, which have their own resources. */
export const setupFactsResource = resource<[], Pick<SetupFacts, 'clients' | 'accounts' | 'invitations'>>({
  name: 'admin-first-steps',
  fetch: async (_, signal) => {
    const [devices, accounts, invitations] = await Promise.all([
      api<ServerDevice[]>('/api/v1/me/devices', { signal }),
      api<unknown[]>('/api/v1/accounts', { signal }),
      api<{ items: unknown[] }>('/api/v1/invitations', { signal }),
    ])
    return { clients: devices.map((d) => d.client), accounts: accounts.length, invitations: invitations.items.length }
  },
  // Read again on coming back from a step (a TV connected, someone invited): three small calls.
  fresh: 5_000,
})

/* ---------- What this browser remembers: per account ---------- */

const KEY = 'protoflix.firstSteps' // i18n-ignore: storage key

/** hidden: the list, on the overview; quiet: only the home's line leading to it. */
type Kept = { hidden?: boolean; quiet?: boolean; skipped?: StepId[] }

export function keptSteps(account: string): Kept {
  try {
    const all = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, Kept>
    return all[account] ?? {}
  } catch {
    return {}
  }
}

export function keepSteps(account: string, change: Kept) {
  try {
    const all = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, Kept>
    all[account] = { ...all[account], ...change }
    localStorage.setItem(KEY, JSON.stringify(all))
  } catch {
    /* no storage: shown again next visit */
  }
}
