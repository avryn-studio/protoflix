import { useEffect, useState } from 'react'
import { RELOAD, resource, useResource } from '../../api/store'
import { api, ApiError } from '../../lib/api'
import { t } from '../../i18n'
import { BLOCKS_VERSION } from './types'
import type { ActionResult, AdminSurface, Block, Client, Context, LaterBlock, LivePatch, LivePatches, Params, SurfacePage } from './types'
export { surfaceListResource, surfacePath, useModuleOrigin, useSurfaces } from './surfaceList'

/*
 * Reading module surfaces (ADR 0030). Two levels: the list of what this
 * account may see on the web, read at start and when modules change; a
 * surface's data, read only while it is on screen, again after its own
 * refresh_s (with If-None-Match: 304, nothing to download), or at once on
 * `surface.updated`. A server without surfaces answers 404: nothing shows.
 */

const base = '/api/v1/surfaces' // i18n-ignore: API path

/** The query of a surface: its parameters as p.<key>, its context as is. */
export function surfaceQuery(params: Params = {}, context: Context = {}) {
  const q = new URLSearchParams({ client: 'web', blocks: String(BLOCKS_VERSION) })
  for (const [k, v] of Object.entries(params).sort(([a], [b]) => a.localeCompare(b))) q.set(`p.${k}`, v)
  if (context.item_id) q.set('item_id', context.item_id)
  if (context.position_ms !== undefined) q.set('position_ms', String(context.position_ms))
  return q.toString()
}

export type Loaded = { module: string; name: string; page: SurfacePage }

/** The last answer per address and its ETag: a 304 gives it back without a body. */
const known = new Map<string, { etag: string; page: SurfacePage }>()

export const surfaceResource = resource<[string, string, string], Loaded>({
  name: 'surface',
  fetch: async ([module, name, query], signal) => {
    const url = `${base}/${encodeURIComponent(module)}/${encodeURIComponent(name)}?${query}`
    const prev = known.get(url)
    let res: Response
    try {
      res = await fetch(url, { credentials: 'include', signal, headers: { Accept: 'application/json', ...(prev ? { 'If-None-Match': prev.etag } : {}) } })
    } catch (e) {
      if (e instanceof DOMException && e.name === 'AbortError') throw e
      throw new ApiError(0, 'network', t.errors.api.network)
    }
    if (res.status === 304 && prev) return { module, name, page: prev.page }
    const json = await res.json().catch(() => null)
    if (!res.ok) throw new ApiError(res.status, json?.code ?? `http_${res.status}`, json?.detail ?? t.errors.api.status(res.status))
    const page = json as SurfacePage
    const etag = res.headers.get('ETag')
    if (etag) known.set(url, { etag, page })
    return { module, name, page }
  },
  // Read again at once when its module says it changed; others stay as they are.
  // A module installed again or updated may draw it otherwise.
  events: {
    'modules.updated': 'signal',
    'surface.updated': (current, payload) => {
      const p = payload as { module?: string; name?: string } | undefined
      return p?.module === current.module && p?.name === current.name ? RELOAD : current
    },
  },
})

/** A surface on screen: read now, then again after its refresh_s while the page is in front. */
export function useSurface(module: string, name: string, params?: Params, context?: Context) {
  const snap = useResource(surfaceResource, module, name, surfaceQuery(params, context))
  const every = Math.max(snap.data?.page.refresh_s ?? 0, 0)
  const { refresh } = snap
  useEffect(() => {
    if (!every) return
    // At least 5 s (the contract's floor), only while the tab is in front.
    const id = window.setInterval(() => {
      if (document.visibilityState === 'visible') void refresh().catch(() => {})
    }, Math.max(every, 5) * 1000)
    return () => window.clearInterval(id)
  }, [every, refresh])
  return snap
}

/** The live elements' changes, by id, merged since the page was read. */
export type LiveMap = ReadonlyMap<string, LivePatch>
const NONE: LiveMap = new Map()

/**
 * The direct of a page (blocks version 2): every live_s seconds while the tab
 * is in front, what changed of its `live` elements, applied without drawing
 * the page again. A page read again (`reload`, a refresh) starts afresh; a 404
 * (a server without the direct) stops it.
 */
export function useLive(module: string, name: string, query: string, page: SurfacePage | undefined, reload: () => void): LiveMap {
  // Keyed by the page itself: a 304 gives back the same one, so what came live stays.
  const [live, setLive] = useState<{ of?: SurfacePage; map: LiveMap }>({ map: NONE })
  const every = page?.live_s ?? 0
  useEffect(() => {
    if (!every || !page) return
    const url = `${base}/${encodeURIComponent(module)}/${encodeURIComponent(name)}/live?${query}`
    // What this run of the direct knows: the last ETag, and whether the server has none.
    const run = { etag: '', stopped: false }
    const ctrl = new AbortController()
    const tick = async () => {
      if (run.stopped || document.visibilityState !== 'visible') return
      try {
        const res = await fetch(url, { credentials: 'include', signal: ctrl.signal, headers: { Accept: 'application/json', ...(run.etag ? { 'If-None-Match': run.etag } : {}) } })
        if (res.status === 304) return
        if (res.status === 404) {
          run.stopped = true
          return
        }
        if (!res.ok) return
        run.etag = res.headers.get('ETag') ?? ''
        const body = (await res.json()) as LivePatches
        if (body.reload) return reload()
        setLive((cur) => {
          const map = new Map(cur.of === page ? cur.map : NONE)
          for (const p of body.patches ?? []) map.set(p.id, { ...map.get(p.id), ...p })
          return { of: page, map }
        })
      } catch {
        // A missed beat: the next one, or the page's own refresh, catches up.
      }
    }
    // At least 2 s (the contract's floor).
    const id = window.setInterval(() => void tick(), Math.max(every, 2) * 1000)
    return () => {
      window.clearInterval(id)
      ctrl.abort()
    }
  }, [module, name, query, every, page, reload])
  return live.of === page ? live.map : NONE
}

/** An element as /live last said it: its own fields, with what changed over them. */
export function patched<T extends { id?: string; live?: boolean }>(x: T, live: LiveMap): T {
  const p = x.live && x.id ? live.get(x.id) : undefined
  return p ? { ...x, ...p } : x
}

/** Calls a surface's action through the server; it answers what to do next. */
export function invokeAction(module: string, surface: string, action: string, body: { params?: Params; values?: Record<string, unknown>; context?: Context }) {
  return api<ActionResult>(`${base}/${encodeURIComponent(module)}/${encodeURIComponent(surface)}/actions/${encodeURIComponent(action)}?client=web&blocks=${BLOCKS_VERSION}`, {
    method: 'POST',
    body,
    // The same click sent twice is done once.
    headers: { 'Idempotency-Key': idempotencyKey() },
  })
}

/** A random key. Not crypto.randomUUID: browsers give it only to https pages and
 *  localhost, and a server on the home network is often opened over plain http. */
export function idempotencyKey(): string {
  const b = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
}

/* ---------- What to draw ---------- */

const KNOWN = new Set(['section', 'list', 'cards', 'stats', 'text', 'actions', 'form', 'empty', 'notice', 'header', 'feature', 'tabs', 'search', 'input', 'chart'])
/** Nesting deeper than the contract allows is not drawn. */
export const MAX_DEPTH = 4

export type Drawn = { kind: 'block'; block: Block } | { kind: 'update' }

/**
 * The blocks this client draws: those it knows; a block of a later version
 * is skipped, or replaced by « update the application » when its module
 * marked it essential.
 */
export function drawable(blocks: (Block | LaterBlock)[] = [], depth = 1): Drawn[] {
  if (depth > MAX_DEPTH) return []
  const out: Drawn[] = []
  for (const b of blocks) {
    // The server already leaves out what is for another client; a page kept from before may not.
    if (b.clients && !b.clients.includes('web')) continue
    const later = (b.since ?? 1) > BLOCKS_VERSION || !KNOWN.has(b.type)
    if (!later) out.push({ kind: 'block', block: b as Block })
    else if (b.essential) out.push({ kind: 'update' })
  }
  return out
}

/** The parameters of a surface page, read from its address. */
export function paramsOf(search: URLSearchParams): Params {
  const out: Params = {}
  for (const [k, v] of search) if (k.startsWith('p.')) out[k.slice(2)] = v
  return out
}

/* ---------- Administration ---------- */

const adminBase = '/api/v1/admin/surfaces' // i18n-ignore: API path

export const adminSurfacesResource = resource<[string], AdminSurface[]>({
  name: 'admin-surfaces',
  fetch: ([module], signal) => api<{ items: AdminSurface[] }>(`${adminBase}?module=${encodeURIComponent(module)}`, { signal }).then((r) => r.items ?? []),
  fresh: 30_000,
  events: { 'modules.updated': 'signal' },
})

/** Shows or hides a surface on a client, and its audience; null goes back to what the module offers. */
export const setSurface = (module: string, name: string, body: { client: Client; enabled?: boolean | null; audience?: string | null }) =>
  api<AdminSurface>(`${adminBase}/${encodeURIComponent(module)}/${encodeURIComponent(name)}`, { method: 'PATCH', body })
