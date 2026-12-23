import type { components } from '../api/schema'
import { resource } from '../api/store'
import { api } from './api'

/** What the first load knows of the books (ADR 0073): whether there are any, and their type. */
export type ApiBook = components['schemas']['BookSummary']

/** Whether this account has any book: the entry of the menu shows only then. */
export const bookCountResource = resource<[], number>({
  name: 'books.count',
  fetch: (_, signal) => api<{ total: number }>('/api/v1/books?limit=1', { signal }).then((r) => r.total), // i18n-ignore: API path
  fresh: 300_000,
  persist: true,
})

export const bookPath = (id: string) => `/livres/${id}`
export const readerPath = (id: string) => `/livres/${id}/lire`
