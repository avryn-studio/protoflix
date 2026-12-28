import type { components } from '../../api/schema'
import { invalidate, resource } from '../../api/store'
import { api, csrfToken } from '../../lib/api'
import { bookCountResource } from '../../lib/books'
import type { ApiBook } from '../../lib/books'
import { getLocale, t } from '../../i18n'

/* The books of the server (ADR 0073): what the pages and the reader read and write. */

type S = components['schemas']
export type { ApiBook } from '../../lib/books'
export type Book = S['Book']
export type BookFile = S['BookFile']
export type BookGroup = S['BookGroup']
export type Bookmark = S['BookBookmark']
export type BookNote = S['BookNote']
export type NoteColor = S['BookNoteColor']
export type BookProgress = S['BookProgress']
export type TocEntry = S['BookTocEntry']
export type BookEdit = S['BookEdit']
export type BookTime = S['BookTime']
export type Content = {
  format: 'epub' | 'pdf'
  pages: number
  lengths: number[]
  toc: TocEntry[]
  rtl: boolean
  fixed: boolean
  password: boolean
}
export type Hit = { chapter: number; offset: number; length: number; before: string; match: string; after: string }
export type Hits = { hits: Hit[]; more: boolean }

export type BookPage = { items: ApiBook[]; next_cursor: string | null; total: number }
export type GroupPage = { items: BookGroup[]; next_cursor: string | null; total: number }

export type BookQuery = { sort?: string; author?: string; series?: string; state?: string; q?: string; library_id?: string; limit?: number }

function search(q: Record<string, string | number | undefined>) {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== '') p.set(k, String(v))
  return p.toString()
}

const root = '/api/v1/books' // i18n-ignore: API path
const of = (id: string) => `${root}/${encodeURIComponent(id)}`

export const listBooks = (q: BookQuery, cursor = '', signal?: AbortSignal) => api<BookPage>(`${root}?${search({ limit: 60, ...q, cursor })}`, { signal })
export const listGroups = (kind: 'authors' | 'series', q: string, cursor = '', signal?: AbortSignal) => api<GroupPage>(`${root}/${kind}?${search({ limit: 100, q, cursor })}`, { signal })

/** The first page of a list; the next ones are the page's own business. */
export const booksResource = resource<[string], BookPage>({
  name: 'books.list',
  fetch: ([q], signal) => listBooks(JSON.parse(q) as BookQuery, '', signal),
  fresh: 60_000,
})
export const groupsResource = resource<['authors' | 'series', string], GroupPage>({
  name: 'books.groups',
  fetch: ([kind, q], signal) => listGroups(kind, q, '', signal),
  fresh: 60_000,
})
export const readingResource = resource<[], ApiBook[]>({
  name: 'books.reading',
  fetch: (_, signal) => api<{ items: ApiBook[] }>(`${root}/reading?limit=20`, { signal }).then((r) => r.items), // i18n-ignore: API path
  fresh: 15_000,
})
export const bookResource = resource<[string], Book>({
  name: 'books.book',
  fetch: ([id], signal) => api(of(id), { signal }),
  fresh: 15_000,
})

/** Lately read, day by day, and the goal. */
export const timeResource = resource<[], BookTime>({
  name: 'books.time',
  fetch: (_, signal) => api(`${root}/time`, { signal }), // i18n-ignore: API path
  fresh: 15_000,
})

/** Everything that says where one stands, or what a book is called: read again. */
export function refreshBooks() {
  for (const r of [booksResource, groupsResource, readingResource, bookResource, bookCountResource, timeResource]) invalidate(r)
}

type Place = S['BookPlace'] & { finished?: boolean }
const progressOf = (id: string, known?: string) => `${of(id)}/progress${known === undefined ? '' : `?known=${encodeURIComponent(known || 'none')}`}`

export const booksApi = {
  get: (id: string, signal?: AbortSignal) => api<Book>(of(id), { signal }),
  edit: (id: string, body: BookEdit) => api<Book>(of(id), { method: 'PATCH', body }),
  remove: (id: string) => api<void>(of(id), { method: 'DELETE', headers: { 'X-Confirm-Delete': 'item' } }),
  /** source « page »: the first page of a PDF, never over another cover. */
  setCover: async (id: string, image: Blob, source: 'manual' | 'page' = 'manual') => {
    const res = await fetch(`${of(id)}/cover?source=${source}`, { method: 'PUT', credentials: 'include', headers: { 'X-CSRF-Token': csrfToken(), 'Content-Type': image.type }, body: image }) // i18n-ignore: API path
    if (!res.ok) throw new Error(String(res.status))
  },
  resetCover: (id: string) => api<Book>(`${of(id)}/cover`, { method: 'DELETE' }),
  /** `known`: the date of the last place this page heard of. The server then refuses to go back behind another device (`book_further`). */
  saveProgress: (id: string, body: Place, known?: string) => api<BookProgress>(progressOf(id, known), { method: 'PUT', body }),
  /** The same as the page goes away: the browser finishes the request alone. */
  saveProgressLeaving: (id: string, body: Place, known: string) =>
    void fetch(progressOf(id, known), {
      method: 'PUT',
      keepalive: true,
      credentials: 'include',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken() },
      body: JSON.stringify(body),
    }).catch(() => {}),
  clearProgress: (id: string) => api<void>(`${of(id)}/progress`, { method: 'DELETE' }),
  /** How long it took, over all the days. */
  time: (id: string, signal?: AbortSignal) => api<BookTime>(`${root}/time?${search({ book_id: id })}`, { signal }),
  setGoal: (minutes: number) => api<void>(`${root}/goal`, { method: 'PUT', body: { minutes } }), // i18n-ignore: API path
  addTime: (id: string, body: { day: string; seconds: number }) => api<void>(`${of(id)}/time`, { method: 'POST', body, keepalive: true }),
  bookmarks: (id: string, signal?: AbortSignal) => api<{ items: Bookmark[] }>(`${of(id)}/bookmarks`, { signal }).then((r) => r.items),
  addBookmark: (id: string, body: S['BookPlace'] & { label?: string }) => api<Bookmark>(`${of(id)}/bookmarks`, { method: 'POST', body }),
  removeBookmark: (id: string, mark: string) => api<void>(`${of(id)}/bookmarks/${encodeURIComponent(mark)}`, { method: 'DELETE' }),
  notes: (id: string, signal?: AbortSignal) => api<{ items: BookNote[] }>(`${of(id)}/notes`, { signal }).then((r) => r.items),
  addNote: (id: string, body: S['BookPlace'] & { length: number; color: NoteColor; quote: string; note?: string }) => api<BookNote>(`${of(id)}/notes`, { method: 'POST', body }),
  editNote: (id: string, note: string, body: { color?: NoteColor; note?: string }) => api<BookNote>(`${of(id)}/notes/${encodeURIComponent(note)}`, { method: 'PATCH', body }),
  removeNote: (id: string, note: string) => api<void>(`${of(id)}/notes/${encodeURIComponent(note)}`, { method: 'DELETE' }),
  content: (id: string, file: string, signal?: AbortSignal) => api<Content>(`${of(id)}/files/${encodeURIComponent(file)}/content`, { signal }),
  search: (id: string, file: string, q: string, signal?: AbortSignal) => api<Hits>(`${of(id)}/files/${encodeURIComponent(file)}/search?${search({ q })}`, { signal }),
  fileUrl: (id: string, file: string) => `${of(id)}/files/${encodeURIComponent(file)}`,
}

export const coverOf = (id: string) => `${of(id)}/cover`

/** « Jules Verne et Pierre-Jules Hetzel », as the page's language joins names. */
export function names(authors: { name: string }[]) {
  if (!authors.length) return t.books.unknownAuthor
  const shown = authors.slice(0, 3).map((a) => a.name)
  return shown.join(', ') + (authors.length > 3 ? '…' : '')
}

/** 43 %, never 100 % before the end nor 0 % once begun. */
export function percentText(p: number) {
  const n = p >= 1 ? 100 : Math.min(99, Math.max(p > 0 ? 1 : 0, Math.floor(p * 100)))
  return new Intl.NumberFormat(getLocale(), { style: 'percent' }).format(n / 100)
}

/** The files that open, the one to propose first: an EPUB fits any screen. */
export const readable = (b: Book) => b.files.filter((f) => f.state === 'ready').sort((a, x) => (a.format === x.format ? 0 : a.format === 'epub' ? -1 : 1))
