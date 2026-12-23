import { errorText } from '../../api/errors'
import { getLocale } from '../../i18n'
import en from '../../i18n/en/requests'
import fr from '../../i18n/fr/requests'
import { ApiError } from '../../lib/api'

/** The server's bound for a note and for the administrator's word (api/openapi.yaml). */
export const NOTE_MAX = 280

/** The texts loaded with the pages, read at each render: the language shown now. */
export const words = () => (getLocale() === 'en' ? en : fr)

/** « Titre (2024), saison 2 »: what a request is about, in one line. */
export function whatOf(r: { title: string; year?: number | null; season?: number | null }): string {
  const name = r.year ? `${r.title} (${r.year})` : r.title
  return r.season === null || r.season === undefined ? name : `${name}, ${words().season(r.season).toLowerCase()}`
}

/** A refusal of the server, said for this module; the common words otherwise. */
export function requestError(e: unknown): string {
  const x = words().errors
  if (e instanceof ApiError) {
    const said: Record<string, string> = {
      request_already_here: x.here,
      request_limit_reached: x.limit,
      request_refused: x.refused,
      request_closed: x.closed,
      request_open_elsewhere: x.openElsewhere,
      metadata_source_off: x.sourceOff,
      provider_unavailable: x.sourceFails,
      rate_limited: x.tooMany,
      validation_failed: x.invalid,
      not_found: x.gone,
    }
    if (said[e.code]) return said[e.code]
  }
  return errorText(e, 'general')
}

/** What the downloads' search is given: a film by its year, a season as releases write it (« Titre S02 »). */
export const downloadSearch = (r: { title: string; year: number | null; season: number | null }): string =>
  r.season !== null && r.season > 0 ? `${r.title} S${String(r.season).padStart(2, '0')}` : r.year && r.season === null ? `${r.title} ${r.year}` : r.title
