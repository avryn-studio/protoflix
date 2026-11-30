import { api, ApiError, csrfToken } from '../../../lib/api'
import { t } from '../../../i18n'
import type { components } from '../../../api/schema'
import type { Card, Graph, NodeInfo, BlueprintError, WidgetSpec } from './model'
import type { ModuleOffer } from '../../../lib/moduleStore'

/*
 * The editor's routes (api/openapi.yaml, /admin/blueprints): drafts kept on this
 * server, the check, the trial, and the package the module store installs.
 */

type S = components['schemas']

export type Manifest = Record<string, unknown> & {
  id: string
  name: string
  settings?: { key: string; label: string; type: string; required?: boolean; default?: unknown; help?: string; min?: number; max?: number; choices?: { value: string; label: string }[] }[]
  surfaces?: Surface[]
  category?: string
  roles?: string[]
  capabilities?: {
    network_hosts?: { host: string; why: string; receives?: string[] }[]
    network_configured?: { setting: string; why: string; receives?: string[] }
    network_public?: { why: string; receives?: string[] }
    storage?: boolean
    timer_min?: number
  }
}

export type Surface = {
  name: string
  placement: string
  clients: Record<string, boolean>
  audience: string
  refresh_s: number
  label: { fr: string; en: string }
  icon: string
}

export type Draft = { id: string; manifest: Manifest; graph: Graph; updated_at: string }
export type DraftAsset = { name: string; size: number; url: string }
export type DraftSummary = S['BlueprintDraftSummary']
export type Example = S['BlueprintExample']
export type Check = Omit<S['BlueprintCheck'], 'nodes' | 'error'> & {
  nodes: Record<string, Record<string, NodeInfo>>
  error?: BlueprintError
}
export type TrialRequest = Omit<S['BlueprintTrialRequest'], 'manifest' | 'graph'>
export type Trial = S['BlueprintTrial']
export type Review = { report: S['BlueprintReview']; sheet: string }

const base = '/api/v1/admin/blueprints'
const enc = encodeURIComponent

export const studioApi = {
  cards: () => api<{ format: number; cards: Card[]; widgets: WidgetSpec[] }>(`${base}/cards`),
  drafts: () => api<{ drafts: DraftSummary[]; can_install: boolean }>(`${base}/drafts`),
  examples: () => api<{ examples: Example[]; installed: Example[] }>(`${base}/examples`),
  start: (id: string, example: string, name: string) => api<Draft>(`${base}/drafts/${enc(id)}/start`, { method: 'POST', body: { example, name } }),
  draft: (id: string) => api<Draft>(`${base}/drafts/${enc(id)}`),
  save: (id: string, manifest: Manifest, graph: Graph) =>
    api<Draft>(`${base}/drafts/${enc(id)}`, { method: 'PUT', body: { manifest, graph } }),
  remove: (id: string) => api<void>(`${base}/drafts/${enc(id)}`, { method: 'DELETE' }),
  check: (manifest: Manifest, graph: Graph, draft: string, signal?: AbortSignal) =>
    api<Check>(`${base}/check`, { method: 'POST', body: { manifest, graph, draft }, signal }),
  assets: (id: string) => api<{ assets: DraftAsset[] }>(`${base}/drafts/${enc(id)}/assets`),
  removeAsset: (id: string, name: string) => api<void>(`${base}/drafts/${enc(id)}/assets/${enc(name)}`, { method: 'DELETE' }),
  putAsset: async (id: string, name: string, file: Blob) => {
    let res: Response
    try {
      res = await fetch(`${base}/drafts/${enc(id)}/assets/${enc(name)}`, {
        method: 'PUT',
        credentials: 'include',
        headers: { Accept: 'application/json', 'Content-Type': 'application/octet-stream', 'X-CSRF-Token': csrfToken() },
        body: file,
      })
    } catch {
      throw new ApiError(0, 'network', t.errors.api.network)
    }
    if (!res.ok) {
      const json = await res.json().catch(() => null)
      throw new ApiError(res.status, json?.code ?? `http_${res.status}`, json?.detail ?? t.errors.api.status(res.status))
    }
  },
  trial: (manifest: Manifest, graph: Graph, req: TrialRequest) =>
    api<Trial>(`${base}/trial`, { method: 'POST', body: { ...req, manifest, graph } }),
  review: (id: string) => api<Review>(`${base}/drafts/${enc(id)}/review`, { method: 'POST' }),
  stage: (id: string) => api<ModuleOffer>(`${base}/drafts/${enc(id)}/stage`, { method: 'POST' }),
  packageUrl: (id: string) => `${base}/drafts/${enc(id)}/package`,
  /** A copy of a draft under a new id, its files with it. */
  duplicate: async (from: string, to: string, name: string) => {
    const d = await studioApi.draft(from)
    await studioApi.save(to, { ...d.manifest, id: to, name }, d.graph)
    const { assets } = await studioApi.assets(from).catch(() => ({ assets: [] as DraftAsset[] }))
    for (const a of assets) {
      const blob = await fetch(a.url, { credentials: 'include' }).then((r) => r.blob())
      await studioApi.putAsset(to, a.name, blob)
    }
  },
}

/** An id suffix made from a name: « Flux RSS à l’accueil » → flux_rss_a_l_accueil. */
export function idFromName(name: string): string {
  return name
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 40)
}

/** A new module: an id of no repository, one page, nothing it calls. */
export function newManifest(id: string, name: string): Manifest {
  return {
    protocol: 1,
    id,
    version: '0.1.0',
    name,
    description: '',
    category: 'metadata',
    support: 'experimental',
    requires: [],
    engine: { id: 'engine.blueprint', format: 1 },
    capabilities: {},
    settings: [],
    surfaces: [],
  }
}
