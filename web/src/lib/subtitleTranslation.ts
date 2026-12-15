import { errorText } from '../api/errors'
import type { components } from '../api/schema'
import { resource } from '../api/store'
import { getLocale, t } from '../i18n'
import { api, ApiError } from './api'

/* Subtitles translated by a model (ADR 0069), for administrators. */

type S = components['schemas']
export type Translations = S['SubtitleTranslations']
export type TranslationItem = Translations['items'][number]
export type TranslationAsk = { source: 'burned' | 'track'; track_id?: string; from?: string; language: string }

/** Where the settings are, on the libraries' page. */
export const ANCHOR = 'traduction-sous-titres' // i18n-ignore: anchor

const path = (id: string) => `/api/v1/items/${encodeURIComponent(id)}/subtitles/translations`

export const translationsResource = resource<[string], Translations>({
  name: 'subtitle-translations',
  fetch: ([id], signal) => api<Translations>(path(id), { signal }),
  fresh: 2_000,
})

export const translationsApi = {
  prepare: (id: string, ask: TranslationAsk) => api<Translations>(path(id), { method: 'POST', body: ask }),
  start: (id: string, destination: string) => api<Translations>(`${path(id)}/start`, { method: 'POST', body: { destination } }),
  forget: (id: string) => api(path(id), { method: 'DELETE' }),
  removeTrack: (id: string, track: string) => api(`/api/v1/items/${encodeURIComponent(id)}/subtitles/${encodeURIComponent(track)}`, { method: 'DELETE' }),
}

/** Why it stopped or was refused, said for a person. */
export const aiReason = (code: string): string | undefined => (t.server.translation.page.reasons as Record<string, string>)[code]

export const aiError = (e: unknown) => (e instanceof ApiError && aiReason(e.code)) || errorText(e, 'catalog')

/** A price of the models' providers, in dollars; under a cent, only that is said. */
export const formatDollars = (n: number) => {
  const say = (x: number) => new Intl.NumberFormat(getLocale(), { style: 'currency', currency: 'USD', currencyDisplay: 'narrowSymbol' }).format(x)
  return n > 0 && n < 0.01 ? `< ${say(0.01)}` : say(n)
}
