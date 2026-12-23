import { BookOpen, Search, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Sentinel } from '../../components/Sentinel'
import { Shelf } from '../../components/Shelf'
import { VirtualGrid } from '../../components/VirtualGrid'
import { Button } from '../../design/primitives/Button'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Select } from '../../design/primitives/Field'
import { PageLoading } from '../../design/primitives/PageLoading'
import { Segmented } from '../../design/primitives/Segmented'
import { useResource } from '../../api/store'
import { useMe } from '../../lib/serverSession'
import { t } from '../../i18n'
import { booksResource, groupsResource, listBooks, listGroups, readingResource } from './data'
import type { ApiBook, BookGroup, BookQuery } from './data'
import { Habit } from './Habit'
import { BookCard, GroupCard, ReadingCard } from './parts'
import styles from './Books.module.css'

/*
 * « Livres » (ADR 0073): the books apart from everything that plays. The address holds
 * what is shown (vue, q, tri, etat, auteur, serie): going back finds it again.
 */

type View = 'books' | 'authors' | 'series'
const views: View[] = ['books', 'authors', 'series']
const sorts = ['title', 'author', 'series', 'added'] as const
const states = ['all', 'unread', 'reading', 'finished'] as const

/** Follows a text after a pause in the typing. */
function useSettled(value: string, ms: number) {
  const [v, set] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => set(value), ms)
    return () => clearTimeout(timer)
  }, [value, ms])
  return v
}

/** The pages after the first, fetched as the end comes near; forgotten when the list changes. */
function useMore<T>(key: string, first: { items: T[]; next_cursor: string | null } | undefined, next: (cursor: string) => Promise<{ items: T[]; next_cursor: string | null }>) {
  const [more, setMore] = useState<{ first: unknown; key: string; items: T[]; cursor: string | null } | null>(null)
  const busy = useRef(false)
  const mine = more && more.key === key && more.first === first ? more : null
  const cursor = mine ? mine.cursor : (first?.next_cursor ?? null)
  const load = () => {
    if (!cursor || busy.current) return
    busy.current = true
    next(cursor)
      .then((p) => setMore({ first, key, items: [...(mine?.items ?? []), ...p.items], cursor: p.next_cursor }))
      .catch(() => {}) // the button stays, to try again
      .finally(() => {
        busy.current = false
      })
  }
  return { items: [...(first?.items ?? []), ...(mine?.items ?? [])], more: cursor !== null, load }
}

export function BooksPage() {
  const [params, setParams] = useSearchParams()
  const me = useMe()
  const view = (views as string[]).includes(params.get('vue') ?? '') ? (params.get('vue') as View) : 'books'
  const sort = params.get('tri') ?? 'title'
  const state = params.get('etat') ?? 'all'
  const author = params.get('auteur') ?? ''
  const series = params.get('serie') ?? ''
  const [text, setText] = useState(params.get('q') ?? '')
  const q = useSettled(text.trim(), 250)
  const all = useResource(booksResource, JSON.stringify({ limit: 1 }))
  const reading = useResource(readingResource).data ?? []

  const set = (patch: Record<string, string>) =>
    setParams(
      (now) => {
        const out = new URLSearchParams(now)
        for (const [k, v] of Object.entries(patch)) {
          if (v) out.set(k, v)
          else out.delete(k)
        }
        return out
      },
      { replace: true, preventScrollReset: true },
    )
  const kept = useRef(set)
  useEffect(() => {
    kept.current = set
  })
  useEffect(() => kept.current({ q }), [q])

  if (all.status === 'error' && !all.data)
    return (
      <div className={styles.page}>
        <EmptyState icon={BookOpen} title={t.books.title} text={t.books.loadFailed} action={<Button variant="contrast" onClick={() => void all.refresh()}>{t.books.retry}</Button>} />
      </div>
    )
  if (!all.data) return <div className={styles.page}><PageLoading shape="grid" /></div>
  if (all.data.total === 0)
    return (
      <div className={styles.page}>
        <header className={styles.head}>
          <h1 className={styles.pageTitle}>{t.books.title}</h1>
        </header>
        <EmptyState
          icon={BookOpen}
          title={t.books.emptyTitle}
          text={t.books.emptyText}
          action={me?.role === 'admin' && <Link to="/admin/bibliotheques" viewTransition className={styles.link}>{t.books.emptyAdmin}</Link>}
        />
      </div>
    )

  const query: BookQuery = { sort: series ? 'series' : sort, state: state === 'all' ? '' : state, author, series, q }
  const narrowed = !!(q || author || series || state !== 'all')
  return (
    <div className={styles.page}>
      <header className={styles.head}>
        <h1 className={styles.pageTitle}>{t.books.title}</h1>
        <p className={styles.pageSub}>{t.books.summary(all.data.total)}</p>
      </header>

      {reading.length > 0 && !narrowed && view === 'books' && (
        <Shelf title={t.books.reading} columns={4} minItemWidth={270}>
          {reading.map((b) => (
            <ReadingCard key={b.id} book={b} />
          ))}
        </Shelf>
      )}

      {!narrowed && view === 'books' && <Habit />}

      <div className={styles.tools}>
        <Segmented label={t.books.views.label} value={view} onChange={(v) => set({ vue: v === 'books' ? '' : v, auteur: '', serie: '' })} options={views.map((id) => ({ id, label: t.books.views[id] }))} />
        <label className={styles.search}>
          <Search size={17} aria-hidden="true" />
          <input type="search" value={text} onChange={(e) => setText(e.target.value)} placeholder={t.books.search} aria-label={t.books.search} />
          {text && (
            <button type="button" onClick={() => setText('')} aria-label={t.books.clearSearch}>
              <X size={16} />
            </button>
          )}
        </label>
        {view === 'books' && (
          <div className={styles.selects}>
            <Select aria-label={t.books.state} value={state} onChange={(e) => set({ etat: e.target.value === 'all' ? '' : e.target.value })}>
              {states.map((s) => (
                <option key={s} value={s}>
                  {t.books.states[s]}
                </option>
              ))}
            </Select>
            {!series && (
              <Select aria-label={t.books.sort} value={sort} onChange={(e) => set({ tri: e.target.value === 'title' ? '' : e.target.value })}>
                {sorts.map((s) => (
                  <option key={s} value={s}>
                    {t.books.sorts[s]}
                  </option>
                ))}
              </Select>
            )}
          </div>
        )}
      </div>

      {view === 'books' ? (
        <BookGrid
          query={query}
          chosen={author || series}
          kind={series ? 'series' : 'author'}
          onClear={() => {
            setText('')
            set({ etat: '', auteur: '', serie: '', q: '' })
          }}
        />
      ) : (
        <GroupGrid key={view} kind={view} q={q} onClear={() => setText('')} />
      )}
    </div>
  )
}

function Nothing({ onClear }: { onClear: () => void }) {
  return <EmptyState icon={Search} title={t.books.noMatch} action={<Button variant="secondary" onClick={onClear}>{t.books.resetFilters}</Button>} />
}

/** The grids' columns are narrower on a phone (Books.module.css). */
const phone = () => window.matchMedia('(max-width: 700px)').matches // i18n-ignore: media query
const cascade = (i: number) => ({ '--i': Math.min(i, 12) }) as CSSProperties

function BookGrid({ query, chosen, kind, onClear }: { query: BookQuery; chosen: string; kind: 'author' | 'series'; onClear: () => void }) {
  const key = JSON.stringify(query)
  const snap = useResource(booksResource, key)
  const { items, more, load } = useMore<ApiBook>(key, snap.data, (cursor) => listBooks(query, cursor))
  if (!snap.data) return snap.status === 'error' ? <p className={styles.note}>{t.books.loadFailed}</p> : <PageLoading shape="grid" />
  // The name of the author or the series chosen, as its first book writes it.
  const name = kind === 'series' ? items[0]?.series?.name : items[0]?.authors.find((a) => a.key === chosen)?.name
  return (
    <section aria-label={name || t.books.title}>
      {chosen && (
        <p className={styles.chosen}>
          <span>{name}</span>
          <button type="button" onClick={onClear} aria-label={t.books.resetFilters}>
            <X size={15} />
          </button>
        </p>
      )}
      {items.length === 0 ? (
        <Nothing onClear={onClear} />
      ) : (
        <VirtualGrid items={items} keyOf={(b) => b.id} renderItem={(b) => <BookCard book={b} series={kind === 'series' && !!chosen} />} className={styles.grid} minItemWidth={phone() ? 104 : 150} gapX={24} gapY={36} ratio={1.8} cellClass={styles.cell} cellStyle={cascade} label={name || t.books.title} />
      )}
      {more && <More load={load} />}
    </section>
  )
}

function GroupGrid({ kind, q, onClear }: { kind: 'authors' | 'series'; q: string; onClear: () => void }) {
  const snap = useResource(groupsResource, kind, q)
  const { items, more, load } = useMore<BookGroup>(kind + q, snap.data, (cursor) => listGroups(kind, q, cursor))
  if (!snap.data) return snap.status === 'error' ? <p className={styles.note}>{t.books.loadFailed}</p> : <PageLoading shape="grid" />
  if (items.length === 0) return <Nothing onClear={onClear} />
  const param = kind === 'series' ? 'serie' : 'auteur'
  return (
    <section aria-label={t.books.views[kind]}>
      <VirtualGrid items={items} keyOf={(g) => g.key} renderItem={(g) => <GroupCard group={g} to={`/livres?${param}=${encodeURIComponent(g.key)}`} />} className={styles.groups} minItemWidth={phone() ? 150 : 200} gapX={24} gapY={36} ratio={1.2} cellClass={styles.cell} cellStyle={cascade} label={t.books.views[kind]} />
      {more && <More load={load} />}
    </section>
  )
}

const More = ({ load }: { load: () => void }) => (
  <div className={styles.more}>
    <Sentinel onVisible={load} />
    <Button variant="secondary" onClick={load}>
      {t.books.more}
    </Button>
  </div>
)
