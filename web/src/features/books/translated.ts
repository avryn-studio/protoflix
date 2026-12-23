import { errorText } from '../../api/errors'
import type { components } from '../../api/schema'
import { resource } from '../../api/store'
import { api, ApiError } from '../../lib/api'
import { languageName, t } from '../../i18n'
import type { Book, BookFile } from './data'

/* Books put into another language by a model (ADR 0076). One that is done is a file of its book. */

type S = components['schemas']
export type Translations = S['BookTranslations']
export type Translation = S['BookTranslation']

const path = (id: string) => `/api/v1/books/${encodeURIComponent(id)}/translations`

export const translationsResource = resource<[string], Translations>({
  name: 'book-translations',
  fetch: ([id], signal) => api<Translations>(path(id), { signal }),
  fresh: 2_000,
})

export const translationsApi = {
  prepare: (id: string, file: string, language: string, pictures = false) => api<Translations>(path(id), { method: 'POST', body: { file_id: file, language, pictures } }),
  start: (id: string, tr: string, destination: string) => api<Translations>(`${path(id)}/${encodeURIComponent(tr)}/start`, { method: 'POST', body: { destination } }),
  stop: (id: string, tr: string) => api<Translations>(`${path(id)}/${encodeURIComponent(tr)}/stop`, { method: 'POST' }),
  remove: (id: string, tr: string) => api<void>(`${path(id)}/${encodeURIComponent(tr)}`, { method: 'DELETE' }),
}

export const isTranslation = (f: BookFile) => f.problem === 'translation' // i18n-ignore: API value
export const translated = (b: Book) => b.files.some(isTranslation)

/** Why it stopped or was refused, said for a person. */
export const reason = (code: string): string | undefined => (t.books.translation.reasons as Record<string, string>)[code]
export const failure = (e: unknown) => (e instanceof ApiError && reason(e.code)) || errorText(e, 'catalog')

/** Three letters, as the server says them; the reader's own language and the usual ones first. */
// i18n-ignore: language codes
export const targets = ['fre', 'eng', 'spa', 'ger', 'ita', 'por', 'dut', 'pol', 'rus', 'jpn', 'chi', 'kor', 'ara', 'tur', 'swe', 'dan', 'nor', 'fin', 'gre', 'heb', 'cze', 'hun', 'rum']

/** The language of a book only written out, in its own words. */
export const asRead = 'und'

/** The name of what was made: a language, or the text as it was read. */
export const madeName = (code?: string) => (code === asRead ? t.books.translation.asRead : languageName(code))

/** « français », inside a sentence. */
export const inLanguage = (code: string) => {
  const n = languageName(code)
  return t.books.translation.lowerCase ? n.toLocaleLowerCase('fr') : n
}
