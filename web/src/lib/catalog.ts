import { useState } from 'react'
import { adminModulesResource } from '../api/resources/admin'
import { translateModule } from './moduleText'
import { at, mutate, resource, useResource } from '../api/store'
import { api } from './api'
import { modules as dl, useModules } from './household'
import { persisted } from './store'
import { tvSources, useTvSources } from './tvsources'
import { errorText } from '../api/errors'
import { t } from '../i18n'
import { useMe, useServerSession } from './serverSession'

/*
 * The module catalogue (ADR 0022): optional features of the server, built in
 * or installed (ADR 0024, lib/moduleStore.ts), switched on, set up, switched
 * off or wiped by the admin. Shapes follow api/openapi.yaml (schema Module).
 *
 * Until the server implements it, the catalogue runs on the demo state:
 * each module's switch and settings are the ones the rest of the app
 * already reads (downloads, Mega-Debrid, Freebox).
 */

export type ModuleState = 'disabled' | 'enabled' | 'needs_setup' | 'error' | 'unavailable'
export type ModuleCategory = 'acquisition' | 'live_tv' | 'metadata' | 'music' | 'system'

export type ModuleSetting = {
  key: string
  label: string
  help?: string
  type: 'bool' | 'int' | 'text' | 'choice' | 'secret'
  value?: unknown
  /** For a secret: whether one is stored (it is never sent back). */
  has_value?: boolean
  default?: unknown
  min?: number
  max?: number
  choices?: { value: string; label: string }[]
}

export type Module = {
  id: string
  name: string
  description: string
  category: ModuleCategory
  support: 'validated' | 'experimental' | 'detected' | 'unsupported'
  state: ModuleState
  state_detail?: string | null
  requires: string[]
  required_by?: string[]
  capabilities?: {
    network?: { host: string; why: string }[]
    listens?: { port: string; why: string }[]
    processes?: string[]
    storage?: string[]
  }
  settings: ModuleSetting[]
  /** What an administrator must know about this module, by code (lib/moduleText.ts). */
  notices?: { code: string; detail?: string }[]
  /** Set for a module installed rather than built in. */
  installation?: { version: string; source: string; source_name: string; official: boolean; previous_version?: string }
}

/* ---------- Demo ---------- */

/** Switches of the demo modules that have no other store. */
// i18n-ignore: storage key and module ids
const switches = persisted('protoflix.catalog.v1', { 'debrid.megadebrid': true, 'livetv.freebox': true } as Record<string, boolean>)

function demoCatalog(m: ReturnType<typeof dl.get>, tv: ReturnType<typeof tvSources.get>, on: Record<string, boolean>): Module[] {
  const tm = t.catalog.modules
  const enabled: Record<string, boolean> = {
    downloads: m.downloads,
    'debrid.megadebrid': !!on['debrid.megadebrid'], // i18n-ignore: module id
    'livetv.freebox': !!on['livetv.freebox'], // i18n-ignore: module id
  }
  const list: Omit<Module, 'state' | 'required_by'>[] = [
    {
      id: 'downloads',
      name: tm.downloads.name,
      description: tm.downloads.description,
      category: 'acquisition',
      support: 'validated',
      requires: [],
      capabilities: {
        network: [
          { host: tm.downloads.hostDirect, why: tm.downloads.whyDirect },
          { host: tm.downloads.hostPeers, why: tm.downloads.whyPeers },
        ],
        listens: m.incomingPort ? [{ port: tm.downloads.port, why: tm.downloads.whyPort }] : [],
        storage: [tm.downloads.storage],
      },
      settings: [
        { key: 'torrents', ...tm.downloads.settings.torrents, type: 'bool', value: m.torrents, default: true },
        { key: 'seeding', ...tm.downloads.settings.seeding, type: 'bool', value: m.seeding, default: false },
        { key: 'seedRatio', ...tm.downloads.settings.seedRatio, type: 'int', value: m.seedRatio, default: 2, min: 0, max: 10 },
        { key: 'limit', ...tm.downloads.settings.limit, type: 'int', value: m.limit, default: 0, min: 0, max: 1000 },
        { key: 'incomingPort', ...tm.downloads.settings.incomingPort, type: 'bool', value: m.incomingPort, default: false },
      ],
    },
    {
      id: 'debrid.megadebrid', // i18n-ignore: module id
      name: 'Mega-Debrid', // i18n-ignore: brand name
      description: tm.megadebrid.description,
      category: 'acquisition',
      support: 'validated',
      requires: ['downloads'],
      capabilities: {
        network: [{ host: 'mega-debrid.eu', why: tm.megadebrid.whyHost }], // i18n-ignore: host name
        storage: [tm.megadebrid.storage],
      },
      settings: [
        { key: 'token', ...tm.megadebrid.settings.token, type: 'secret', has_value: m.debrid.connected },
        { key: 'torrents', ...tm.megadebrid.settings.torrents, type: 'bool', value: m.debrid.torrents, default: true },
        { key: 'hosters', ...tm.megadebrid.settings.hosters, type: 'bool', value: m.debrid.hosters, default: true },
      ],
    },
    {
      id: 'livetv.freebox', // i18n-ignore: module id
      name: 'TV Freebox', // i18n-ignore: brand name
      description: tm.freebox.description,
      category: 'live_tv',
      support: 'experimental',
      requires: [],
      capabilities: {
        network: [
          { host: 'mafreebox.freebox.fr', why: tm.freebox.whyBox }, // i18n-ignore: host name
          { host: tm.freebox.hostGuide, why: tm.freebox.whyGuide },
        ],
        processes: [tm.freebox.process],
        storage: [tm.freebox.segments, tm.freebox.token],
      },
      settings: [
        {
          key: 'scope',
          label: tm.freebox.settings.scope,
          type: 'choice',
          value: tv.freebox.scope === 'tnt' ? 'tnt' : 'all',
          default: 'all',
          choices: [
            { value: 'all', label: tm.freebox.settings.all },
            { value: 'tnt', label: tm.freebox.settings.tnt },
          ],
        },
        { key: 'max_streams', ...tm.freebox.settings.maxStreams, type: 'int', value: tv.freebox.maxStreams, default: 2, min: 1, max: 4 },
        { key: 'xmltv_url', ...tm.freebox.settings.xmltv, type: 'text', value: tv.xmltv, default: '' },
        { key: 'pvr', label: tm.freebox.settings.pvr, type: 'bool', value: tv.freebox.pvr, default: false },
      ],
    },
  ]

  return list.map((mod) => {
    let state: ModuleState = enabled[mod.id] ? 'enabled' : 'disabled'
    let detail: string | null = null
    if (state === 'enabled' && mod.id === 'debrid.megadebrid' && !m.debrid.connected) [state, detail] = ['needs_setup', tm.megadebrid.needsSetup] // i18n-ignore: module id
    if (state === 'enabled' && mod.id === 'livetv.freebox' && tv.freebox.state !== 'linked') [state, detail] = ['needs_setup', tm.freebox.needsSetup] // i18n-ignore: module id
    return {
      ...mod,
      state,
      state_detail: detail,
      required_by: list.filter((o) => o.requires.includes(mod.id) && enabled[o.id]).map((o) => o.id),
    }
  })
}

function demoEnable(id: string, on: boolean) {
  if (id === 'downloads') dl.set((m) => ({ ...m, downloads: on }))
  else switches.set((s) => ({ ...s, [id]: on }))
}

function demoSettings(id: string, patch: Record<string, unknown>) {
  if (id === 'downloads') dl.set((m) => ({ ...m, ...patch }))
  // i18n-ignore: module id
  if (id === 'debrid.megadebrid') {
    const { token, ...rest } = patch
    dl.set((m) => ({
      ...m,
      debrid: { ...m.debrid, ...rest, // null removes the secret (ADR 0022 contract); a string replaces it.
      ...(token !== undefined ? { connected: token !== null, account: token !== null ? m.debrid.account || 'camille' : '' } : {}) },
    }))
  }
  // i18n-ignore: module id
  if (id === 'livetv.freebox') {
    const { xmltv_url, max_streams, ...rest } = patch
    tvSources.set((s) => ({
      ...s,
      xmltv: xmltv_url !== undefined ? String(xmltv_url) : s.xmltv,
      freebox: { ...s.freebox, ...rest, ...(max_streams !== undefined ? { maxStreams: Number(max_streams) } : {}) },
    }))
  }
}

function demoPurge(id: string) {
  if (id === 'downloads') dl.set((m) => ({ ...m, torrents: true, seeding: false, limit: 0, seedRatio: 2, seedHours: 0, incomingPort: false }))
  // i18n-ignore: module ids
  if (id === 'debrid.megadebrid') dl.set((m) => ({ ...m, debrid: { connected: false, account: '', premiumUntil: '', torrents: true, hosters: true } }))
  // i18n-ignore: module id
  if (id === 'livetv.freebox') tvSources.set((s) => ({ ...s, xmltv: '', freebox: { ...s.freebox, state: 'detected', channels: 0, scope: 'all', pvr: false, maxStreams: 2 } }))
}

/* ---------- Hook ---------- */

export type Catalog = {
  modules: Module[]
  source: 'server' | 'demo'
  /** On a server: the catalogue is being read, or could not be (never the demo in its place). */
  status: 'loading' | 'ready' | 'failed'
  error: string
  enable: (id: string, on: boolean) => Promise<void>
  update: (id: string, settings: Record<string, unknown>) => Promise<void>
  purge: (id: string) => Promise<void>
  /** Asks the server again (a module's own screen changed its state). */
  reload: () => void
}

/**
 * The admin catalogue: the server's when signed in to one, else the demo.
 * Decided by the session, never by whether data has come: a server slow to
 * answer, or failing, shows that, not demo modules in its place.
 */
export function useCatalog(): Catalog {
  const onServer = useServerSession().state === 'signed_in'
  const m = useModules()
  const tv = useTvSources()
  const on = switches.use()
  // The server's catalogue, from the data layer (shared with the rail's badges).
  const snap = useResource(adminModulesResource)
  const server = (snap.data as Module[] | undefined) ?? null
  const [error, setError] = useState('')
  const load = () => void snap.refresh()

  const call = async (fn: () => Promise<unknown>) => {
    setError('')
    try {
      await mutate(fn, { invalidate: [at(adminModulesResource)] })
    } catch (e) {
      setError(errorText(e, 'modules'))
      throw e
    }
  }

  if (onServer) {
    const patch = (id: string, body: unknown) => api<Module>(`/api/v1/admin/modules/${encodeURIComponent(id)}`, { method: 'PATCH', body })
    return {
      modules: (server ?? []).map(translateModule),
      source: 'server',
      status: server ? 'ready' : snap.status === 'error' ? 'failed' : 'loading',
      error: error || (!server && snap.status === 'error' ? errorText(snap.error, 'modules') : ''),
      enable: (id, enabled) => call(() => patch(id, { enabled })),
      update: (id, settings) => call(() => patch(id, { settings })),
      purge: (id) => call(() => api<void>(`/api/v1/admin/modules/${encodeURIComponent(id)}/purge`, { method: 'POST', headers: { 'X-Confirm-Purge': id } })),
      reload: load,
    }
  }
  return {
    modules: demoCatalog(m, tv, on),
    source: 'demo',
    status: 'ready',
    error: '',
    enable: async (id, enabled) => demoEnable(id, enabled),
    update: async (id, settings) => demoSettings(id, settings),
    purge: async (id) => demoPurge(id),
    reload: () => {},
  }
}

/**
 * Ids of the active modules, for navigation (any account). Server first;
 * the demo state otherwise.
 */
const activeModulesResource = resource<[], string[]>({
  name: 'active-modules',
  fetch: (_, signal) => api<string[]>('/api/v1/modules', { signal }),
  fresh: 60_000,
  events: { 'modules.updated': 'signal' },
  // Instant navigation on the next visit, read again behind.
  persist: true,
})

export function useActiveModules(): Set<string> {
  const m = useModules()
  const on = switches.use()
  const server = useResource(activeModulesResource).data
  const onServer = useServerSession().state === 'signed_in'
  // Signed in to a server: its answer or nothing yet, never the demo's switches.
  if (onServer || server) return new Set(server ?? [])
  const ids = Object.entries(on)
    .filter(([, v]) => v)
    .map(([k]) => k)
  return new Set(m.downloads ? ['downloads', ...ids] : ids)
}

/** Live TV runs on this server: at least one of its sources is on. */
export function useTvModuleOn(): boolean {
  const active = useActiveModules()
  return active.has('livetv.freebox') || active.has('livetv.iptv') // i18n-ignore: module ids
}

/** Live TV for this account: a source runs, and the admin has not closed it to the account. */
export function useTvAllowed(): boolean {
  const on = useTvModuleOn()
  const me = useMe()
  return on && me?.policy.live_tv_allowed !== false
}
