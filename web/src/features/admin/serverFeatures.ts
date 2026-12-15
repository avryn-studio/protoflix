import type { components } from '../../api/schema'
import { invalidate, put, resource } from '../../api/store'
import { api } from '../../lib/api'
import type { Module } from '../../lib/catalog'
import { translateModule } from '../../lib/moduleText'

/*
 * Functions of the server the administrator sets (ServerFeature, api/openapi.yaml):
 * the updates and the metadata sources. A module's shape and guarantees (off
 * until said yes, hosts shown before, secrets never sent back) without the
 * catalogue: each is set where it is used.
 */

export type ServerFeature = Pick<Module, 'id' | 'name' | 'description' | 'state' | 'state_detail' | 'capabilities' | 'settings' | 'notices'>

export type FeatureChange = { enabled?: boolean; settings?: Record<string, unknown> }

const base = '/api/v1/admin/metadata-sources' // i18n-ignore: API path

/** TMDB, then MusicBrainz. */
export const metadataSourcesResource = resource<[], ServerFeature[]>({
  name: 'admin-metadata-sources',
  fetch: (_, signal) => api<{ items: ServerFeature[] }>(base, { signal }).then((r) => r.items.map(translateModule)),
  fresh: 60_000,
  events: { 'modules.updated': 'signal' },
})

export const metadataApi = {
  set: async (id: string, change: FeatureChange) => {
    const f = translateModule(await api<ServerFeature>(`${base}/${encodeURIComponent(id)}`, { method: 'PATCH', body: change }))
    invalidate(metadataSourcesResource)
    return f
  },
  /** Forgets its settings, key included; the records already fetched stay. */
  purge: async (id: string) => {
    await api(`${base}/${encodeURIComponent(id)}/purge`, { method: 'POST', headers: { 'X-Confirm-Purge': id } })
    invalidate(metadataSourcesResource)
  },
}

export type TranslationSetup = components['schemas']['SubtitleTranslationSetup'] & { feature: ServerFeature }
export type TranslationTrial = { read: string; text: string; duration_ms: number; usage: components['schemas']['AIUsage'] }

const translation = '/api/v1/admin/subtitle-translation' // i18n-ignore: API path
const translated = (s: TranslationSetup): TranslationSetup => ({ ...s, feature: translateModule(s.feature) })

/** The translation of subtitles by a model (ADR 0069): its settings and where the lines would go. */
export const subtitleTranslationResource = resource<[], TranslationSetup>({
  name: 'admin-subtitle-translation',
  fetch: (_, signal) => api<TranslationSetup>(translation, { signal }).then(translated),
  fresh: 60_000,
  events: { 'modules.updated': 'signal' },
})

export const translationApi = {
  set: async (change: FeatureChange) => {
    const s = translated(await api<TranslationSetup>(translation, { method: 'PATCH', body: change }))
    put(subtitleTranslationResource, [], s)
    return s
  },
  trial: (language: string) => api<TranslationTrial>(`${translation}/trial`, { method: 'POST', body: { language } }),
  purge: async (id: string) => {
    await api(`${translation}/purge`, { method: 'POST', headers: { 'X-Confirm-Purge': id } })
    invalidate(subtitleTranslationResource)
  },
}
