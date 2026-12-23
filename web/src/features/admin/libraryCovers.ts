import { resource } from '../../api/store'
import { api } from '../../lib/api'
import type { ApiItem } from '../../lib/library'
import type { ApiLibrary } from '../../lib/serverAdmin'

/** The pictures of a library: posters, album covers, or stills of home videos. */
export type Covers = { shape: 'poster' | 'square' | 'still'; urls: string[] }

/** More than a card's band shows at its widest. */
const SHOWN = 12

/** What a page of titles gives to show: one picture each, the first of the kinds asked for. */
export function coversOf(items: Pick<ApiItem, 'artwork'>[], kinds: string[]): string[] {
  const urls = items.map((it) => kinds.map((k) => it.artwork?.find((a) => a.kind === k)?.url).find(Boolean))
  return [...new Set(urls.filter((u): u is string => !!u))].slice(0, SHOWN)
}

/** The latest titles of a library that have a picture, as its card shows them. */
export const libraryCoversResource = resource<[string, ApiLibrary['kind']], Covers>({
  name: 'library-covers',
  // i18n-ignore: API paths and artwork kinds
  fetch: async ([id, kind], signal) => {
    const page = `library_id=${encodeURIComponent(id)}&limit=40`
    if (kind === 'music') {
      const r = await api<{ items: { cover_url: string }[] }>(`/api/v1/music/albums?${page}`, { signal })
      return { shape: 'square', urls: r.items.map((a) => a.cover_url).slice(0, SHOWN) }
    }
    if (kind === 'books') {
      const r = await api<{ items: { cover_url: string | null }[] }>(`/api/v1/books?${page}&sort=added`, { signal })
      return { shape: 'poster', urls: r.items.flatMap((b) => b.cover_url ?? []).slice(0, SHOWN) }
    }
    const r = await api<{ items: ApiItem[] }>(`/api/v1/items?${page}`, { signal })
    if (kind === 'movies' || kind === 'series') return { shape: 'poster', urls: coversOf(r.items, ['poster']) }
    return { shape: 'still', urls: coversOf(r.items, ['thumb', 'still', 'backdrop']) }
  },
  fresh: 5 * 60_000,
  events: { 'catalog.changed': 'signal' },
})
