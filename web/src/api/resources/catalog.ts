import { api } from '../../lib/api'
import type { ApiItem } from '../../lib/library'
import { peek, put, resource } from '../store'

export type ItemPage = { items: ApiItem[]; next_cursor: string | null; people?: PersonHit[] }
/** A person a search found (first page only, 8 at most), with the works of theirs the account sees. */
export type PersonHit = { id: string; name: string; photo_url: string | null; work_count?: number }

/** Results read per page: a screen of posters and a little more (frontend.md §3.10). */
export const PAGE_SIZE = 60

const searchUrl = (q: string, cursor?: string) =>
  // i18n-ignore: API path
  `/api/v1/search?q=${encodeURIComponent(q)}&limit=${PAGE_SIZE}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`

/**
 * The first page of a search (films, series, personal videos the account
 * may see), titles first, then fragments found inside titles. Further
 * pages are appended to it.
 */
export const searchResource = resource<[string], ItemPage>({
  name: 'search',
  fetch: ([q], signal) => api<ItemPage>(searchUrl(q), { signal }),
  fresh: 60_000,
  // What a library lists changed (scan, identification, correction, source offline…): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

export const searchPage = (q: string, cursor: string) => api<ItemPage>(searchUrl(q, cursor))

/*
 * The whole catalogue of one kind, as the server orders it (latest addition
 * first). Read page by page: the first page shows at once and the rest
 * fills in behind (`complete` false meanwhile), so a large library opens
 * as fast as a small one. It serves only the search by title within a kind
 * (GET /items has no text search); the home and the catalogue pages read
 * what they show, filtered on the server (browseResource).
 */
export type CatalogKind = 'movie' | 'series' | 'personal_video'
export type CatalogIndex = { items: ApiItem[]; complete: boolean }

const INDEX_PAGE = 200

export const catalogResource = resource<[CatalogKind], CatalogIndex>({
  name: 'catalog',
  fetch: async ([kind], signal) => {
    const items: ApiItem[] = []
    // A re-read keeps the complete list on screen until the new one is whole.
    const showPartial = peek(catalogResource, kind)?.complete !== true
    let cursor: string | null = null
    for (;;) {
      // i18n-ignore: API path
      const page: ItemPage = await api<ItemPage>(`/api/v1/items?kind=${kind}&limit=${INDEX_PAGE}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`, { signal })
      items.push(...page.items)
      cursor = page.next_cursor
      if (!cursor) break
      if (showPartial && !signal.aborted) put(catalogResource, [kind], { items: [...items], complete: false })
    }
    return { items, complete: true }
  },
  fresh: 60_000,
  // What a library lists changed (scan, identification, correction, source offline…): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

/*
 * One kind of the catalogue, filtered and sorted by the server (GET /items):
 * the first page carries the total under those filters, further pages are
 * appended as the grid scrolls. The choices left under the other filters
 * come from GET /items/facets, so a filter that would empty the page is
 * never offered.
 */
export type BrowseFilters = {
  /** Every kind when absent (a person's or a saga's works). */
  kind?: CatalogKind
  genre?: string | null
  /** One year: year_min = year_max. */
  year?: number | null
  quality?: '2160p' | 'hdr' | null
  /** The works of one person, or of one saga. */
  person?: string | null
  collection?: string | null
  /** mine, shared, or a link's id (ADR 0050). */
  origin?: string | null
  sort?: 'added_desc' | 'title_asc' | 'year_desc'
}
export type BrowsePage = ItemPage & { total?: number }
export type Facets = {
  total: number
  genres: { value: string; count: number }[]
  years: { value: number; count: number }[]
  qualities: { value: '2160p' | 'hdr'; count: number }[]
}

/** The query of a filtered read, in a stable order (it is also the cache key). */
export function browseQuery(f: BrowseFilters, withSort = true) {
  const q = new URLSearchParams(f.kind ? { kind: f.kind } : {})
  if (f.person) q.set('person_id', f.person)
  if (f.collection) q.set('collection_id', f.collection)
  if (f.genre) q.set('genre', f.genre)
  if (f.year) {
    q.set('year_min', String(f.year))
    q.set('year_max', String(f.year))
  }
  if (f.quality) q.set('quality', f.quality)
  if (f.origin) q.set('origin', f.origin)
  if (withSort && f.sort && f.sort !== 'added_desc') q.set('sort', f.sort)
  return q.toString()
}

// i18n-ignore: API path
const itemsUrl = (query: string, cursor?: string) => `/api/v1/items?${query}&limit=${PAGE_SIZE}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`

export const browseResource = resource<[string], BrowsePage>({
  name: 'catalog.browse',
  fetch: ([query], signal) => api<BrowsePage>(itemsUrl(query), { signal }),
  fresh: 60_000,
  // What a library lists changed (scan, identification, correction, source offline…): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

/** The next page of a filtered read, appended to what is shown. */
export async function browseMore(query: string) {
  const page = peek(browseResource, query)
  if (!page?.next_cursor) return
  const next = await api<BrowsePage>(itemsUrl(query, page.next_cursor))
  put(browseResource, [query], { ...page, items: [...page.items, ...next.items], next_cursor: next.next_cursor })
}

export const facetsResource = resource<[string], Facets>({
  name: 'catalog.facets',
  // i18n-ignore: API path
  fetch: ([query], signal) => api<Facets>(`/api/v1/items/facets?${query}`, { signal }),
  fresh: 60_000,
  // What a library lists changed (scan, identification, correction, source offline…): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

/*
 * The linked servers whose titles this account sees (ADR 0050), each with its newest: a read per
 * link (`origin=`), rather than looking for them in the whole catalogue. A link sharing nothing
 * visible is left out, so a filter or a row is never empty. An older server without links: none.
 */
export type SharedOrigin = { id: string; name: string; items: ApiItem[] }
/** A home row's length. */
export const ROW = 21

export const sharedOriginsResource = resource<[], SharedOrigin[]>({
  name: 'catalog.origins',
  fetch: async (_, signal) => {
    // i18n-ignore: API path
    const links = await api<{ id: string; peer_name: string }[]>('/api/v1/federation/links', { signal }).catch(() => [])
    const rows = await Promise.all(
      links.map(async (l) => {
        // i18n-ignore: API path
        const page = await api<ItemPage>(`/api/v1/items?origin=${encodeURIComponent(l.id)}&limit=${ROW}`, { signal }).catch(() => null)
        return page?.items.length ? { id: l.id, name: page.items[0].origin?.peer_name ?? l.peer_name, items: page.items } : null
      }),
    )
    return rows.filter((r): r is SharedOrigin => r !== null)
  },
  fresh: 60_000,
  // What a library lists changed (a link's titles arrive or go too): read again under this account's rights.
  events: { 'catalog.changed': 'signal' },
})

/* People and sagas (GET /people/{id}, /collections/{id}): only those with a work the account may see (404 otherwise). */
export type CreditRole = 'actor' | 'director' | 'writer' | 'creator'
export type Person = {
  id: string
  name: string
  photo_url: string | null
  biography?: string
  /** AAAA-MM-JJ, absent when unknown. */
  birthday?: string
  deathday?: string
  birthplace?: string
  /** What they did on each work the account sees: one line per role. */
  credits?: { item_id: string; role: CreditRole; character?: string }[]
}
/** A work of the saga, here or not (item_id null: not on this server), in release order. */
export type CollectionPart = { title: string; year: number | null; poster_url: string | null; item_id: string | null }
export type Collection = { id: string; name: string; poster_url: string | null; backdrop_url: string | null; item_count: number; parts?: CollectionPart[] }

export const personResource = resource<[string], Person>({
  name: 'person',
  fetch: ([id], signal) => api<Person>(`/api/v1/people/${encodeURIComponent(id)}`, { signal }),
  fresh: 5 * 60_000,
})

export const collectionResource = resource<[string], Collection>({
  name: 'collection',
  fetch: ([id], signal) => api<Collection>(`/api/v1/collections/${encodeURIComponent(id)}`, { signal }),
  fresh: 5 * 60_000,
  events: { 'catalog.changed': 'signal' },
})
