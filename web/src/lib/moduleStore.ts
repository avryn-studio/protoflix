import { useEffect, useState } from 'react'
import { adminModulesResource } from '../api/resources/admin'
import { at, mutate } from '../api/store'
import { errorText } from '../api/errors'
import { api, ApiError, csrfToken } from './api'
import { t } from '../i18n'

/*
 * What can be installed (ADR 0024). Asking repositories what exists is always the
 * administrator's act: opening this screen calls nobody.
 * Shapes follow api/openapi.yaml (ModuleStore, ModuleOffer).
 */

export type ModuleOffer = {
  source: string
  source_name: string
  official: boolean
  id: string
  name: string
  description: string
  category: string
  version: string
  sequence: number
  size: number
  network: { host?: string; raw?: boolean; why: string; receives?: string[] }[]
  /** A described module keeps data; runs by itself every timer_min minutes at the most often. */
  storage?: boolean
  /** The server's requests a described module answers: "search". */
  roles?: string[]
  timer_min?: number
  /** Where it shows in the clients, and to whom (audit V1, 5.2): agreed to before it is installed. */
  surfaces?: { name: string; placement: string; audience: string }[]
  capabilities_digest: string
  added_capabilities: string[]
  installed_version?: string
  update: boolean
  /** A file waiting to be installed. */
  token?: string
}

export type ModuleSource = { id: string; name: string; url: string; public_key?: string; official: boolean; error?: string }

export type StoreOverview = {
  confinement: { files: boolean; reason?: string }
  sources: ModuleSource[]
  offers: ModuleOffer[]
  checked_at: string | null
}

const base = '/api/v1/admin/module-store'

async function uploadFile(file: File): Promise<ModuleOffer> {
  let res: Response
  try {
    res = await fetch(`${base}/files`, {
      method: 'POST',
      credentials: 'include',
      headers: { Accept: 'application/json', 'Content-Type': 'application/octet-stream', 'X-CSRF-Token': csrfToken() },
      body: file,
    })
  } catch {
    throw new ApiError(0, 'network', t.errors.api.network)
  }
  const json = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, json?.code ?? `http_${res.status}`, json?.detail ?? t.errors.api.status(res.status))
  return json as ModuleOffer
}

export type ModuleStore = {
  overview: StoreOverview | null
  error: string
  busy: boolean
  check: () => Promise<void>
  /** True once installed; false when refused (the reason is in `error`). */
  install: (o: ModuleOffer, acceptRisk: boolean) => Promise<boolean>
  upload: (file: File) => Promise<ModuleOffer | null>
  addSource: (name: string, url: string, publicKey: string) => Promise<boolean>
  /** True once done; false when refused (the reason is in `error`). */
  removeSource: (id: string) => Promise<boolean>
  rollback: (moduleId: string) => Promise<boolean>
}

/** Null overview: the server has no store (the demo, or a role without it). */
export function useModuleStore(): ModuleStore {
  const [overview, setOverview] = useState<StoreOverview | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let live = true
    api<StoreOverview>(base)
      .then((o) => live && setOverview(o))
      .catch(() => {})
    return () => {
      live = false
    }
  }, [])

  /** One action at a time, its refusal in the interface's language. */
  const run = async <T,>(fn: () => Promise<T>): Promise<T | undefined> => {
    setError('')
    setBusy(true)
    try {
      return await mutate(fn, { invalidate: [at(adminModulesResource)] })
    } catch (e) {
      setError(errorText(e, 'modules'))
      return undefined
    } finally {
      setBusy(false)
    }
  }
  const refresh = () => api<StoreOverview>(base).then(setOverview)

  return {
    overview,
    error,
    busy,
    check: async () => {
      const o = await run(() => api<StoreOverview>(`${base}/check`, { method: 'POST' }))
      if (o) setOverview(o)
    },
    install: async (o, acceptRisk) => {
      const body = { capabilities_digest: o.capabilities_digest, accept_risk: acceptRisk }
      // Success is the call resolving, whatever its body (an empty answer is still a yes).
      const done = await run(() =>
        (o.token
          ? api(`${base}/files/${encodeURIComponent(o.token)}/install`, { method: 'POST', body })
          : api(`${base}/install`, { method: 'POST', body: { ...body, source: o.source, module: o.id, sequence: o.sequence } })
        ).then(() => true),
      )
      await refresh().catch(() => {})
      return done === true
    },
    upload: async (file) => (await run(() => uploadFile(file))) ?? null,
    addSource: async (name, url, publicKey) => {
      const done = await run(() => api(`${base}/sources`, { method: 'POST', body: { name, url, public_key: publicKey, accept_risk: true } }).then(() => true))
      await refresh().catch(() => {})
      return done === true
    },
    removeSource: async (id) => {
      const done = await run(() => api(`${base}/sources/${encodeURIComponent(id)}`, { method: 'DELETE' }).then(() => true))
      await refresh().catch(() => {})
      return done === true
    },
    rollback: async (moduleId) => {
      const done = await run(() => api(`/api/v1/admin/modules/${encodeURIComponent(moduleId)}/rollback`, { method: 'POST' }).then(() => true))
      await refresh().catch(() => {})
      return done === true
    },
  }
}
