import { resource, useResourceIf } from '../../api/store'
import { api } from '../../lib/api'
import { useOnServer } from '../../lib/library'
import { originOf } from './origin'
import type { Origin } from './origin'
import { BLOCKS_VERSION } from './types'
import type { Params, SurfaceSummary } from './types'

/*
 * The list of module surfaces (ADR 0030) and a page's address: what the
 * menu, the home and a title's page need to know whether to show any. Kept
 * apart from their drawing and reading, which load only where a surface is.
 */

const base = '/api/v1/surfaces' // i18n-ignore: API path

/** What this account may see on the web, every placement. */
export const surfaceListResource = resource<[], SurfaceSummary[]>({
  name: 'surfaces',
  fetch: (_, signal) => api<{ surfaces: SurfaceSummary[] }>(`${base}?client=web&blocks=${BLOCKS_VERSION}`, { signal }).then((r) => r.surfaces ?? []),
  fresh: 60_000,
  events: { 'modules.updated': 'signal' },
})

/** The surfaces of one placement, on a server only (the demo has none). */
export function useSurfaces(placement: string): SurfaceSummary[] {
  const onServer = useOnServer()
  const list = useResourceIf(onServer, surfaceListResource).data ?? []
  return list.filter((s) => s.placement === placement)
}

/** Whose a module is, from the list (its id on a server that does not say). */
export function useModuleOrigin(module: string): Origin {
  const onServer = useOnServer()
  return originOf(module, useResourceIf(onServer, surfaceListResource).data ?? [])
}

/** A surface's own page, with its parameters in the address (?p.scope=all). */
export const surfacePath = (module: string, name: string, params: Params = {}) => {
  const q = new URLSearchParams(Object.entries(params).map(([k, v]) => [`p.${k}`, v]))
  const s = q.toString()
  return `/m/${encodeURIComponent(module)}/${encodeURIComponent(name)}${s ? `?${s}` : ''}`
}
