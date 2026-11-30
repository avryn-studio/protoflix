import { ArrowDownUp, Clapperboard, Link2, Search, Tv, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { DropZone } from '../downloads/DropZone'
import { browseMore, browseQuery, browseResource, facetsResource, sharedOriginsResource } from '../../api/resources/catalog'
import type { BrowseFilters, CatalogKind } from '../../api/resources/catalog'
import { errorText } from '../../api/errors'
import { useResource, useResourceIf } from '../../api/store'
import { Sentinel } from '../../components/Sentinel'
import { Button } from '../../design/primitives/Button'
import type { CSSProperties } from 'react'
import { Link, useLocation, useSearchParams } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import { PosterCard } from '../../components/PosterCard'
import { VirtualGrid } from '../../components/VirtualGrid'
import { Skeleton } from '../../design/primitives/Skeleton'
import { EmptyState } from '../../design/primitives/EmptyState'
import { buttonClass } from '../../design/primitives/buttonClass'
import { useServerSession } from '../../lib/serverSession'
import { compareText, formatLeft, t } from '../../i18n'
import { TechBadge } from '../../components/ui/TechBadge'
import { browseItems, featured } from '../../data/mock'
import { allSeries } from '../../data/titles'
import { titlePath } from '../../lib/routes'
import { markCardArt } from '../../lib/sharedArt'
import type { PosterItem } from '../../components/PosterCard'
import type { MediaSummary } from '../../data/types'
import { toPoster, toSummary, useServerCatalogue } from '../../lib/library'
import type { ApiItem, ServerCatalogue } from '../../lib/library'
import type { TitleDetail } from '../../data/titles'
import { useAmbient } from '../../lib/ambient'
import { usePhone } from '../../lib/phone'
import { mediaSrc } from '../../lib/media'
import { pointerVars, useSlidingIndicator } from '../../lib/motion'
import styles from './BrowsePage.module.css'

export type CatalogueKind = 'films' | 'series'

const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()

const pointer = pointerVars<HTMLElement>()

/** One shape for both catalogues, so filtering and sorting are shared. */
type Entry = {
  id: string
  title: string
  year: number
  genres: string[]
  /** Quality filter values this title answers to. */
  qualities: string[]
  order: number
  /** The link it came on (ADR 0050); absent for this server's own. */
  origin?: string
}

/** Everything a catalogue page draws: the demo's, or a real server's. */
type Source = {
  filmEntries: Entry[]
  seriesEntries: Entry[]
  films: PosterItem[]
  series: TitleDetail[]
  spotlight: Record<CatalogueKind, Spot | undefined>
  /** False while a server's next pages are still arriving. */
  complete: boolean
}
type Spot = Pick<MediaSummary, 'id' | 'title' | 'tint' | 'backdrop' | 'artwork' | 'focusX'>

const qualitiesOf = (badges: string[]) => [
  ...(badges.includes('4K UHD') ? ['4K UHD'] : []),
  // i18n-ignore: technical names
  ...(badges.some((b) => b === 'HDR10' || b === 'Dolby Vision' || b === 'HLG') ? ['HDR'] : []),
]

/** A server series, as its wide card draws it. */
function toSeriesCard(it: ApiItem): TitleDetail {
  const m = toSummary(it)
  return { ...m, tint: m.tint ?? '#5a5a62', credits: [], file: { container: '', size: '', video: '', audio: [], subtitles: [] }, trailers: [] }
}

/** The key art at the top: the first title that has a backdrop, else the first title. */
const spotOf = (items: ApiItem[]): Spot | undefined => items.map(toSummary).find((m) => m.backdrop) ?? (items[0] ? toSummary(items[0]) : undefined)

function serverSource(c: ServerCatalogue): Source {
  const films = c.movies.map(toPoster)
  const series = c.series.map(toSeriesCard)
  return {
    films,
    series,
    filmEntries: c.movies.map((m, i) => ({ id: m.id, title: m.title, year: m.year ?? 0, genres: m.genres ?? [], qualities: qualitiesOf(toSummary(m).badges), order: i, origin: m.origin?.link_id })),
    seriesEntries: series.map((m, i) => ({ id: m.id, title: m.title, year: m.year, genres: m.genres, qualities: qualitiesOf(m.badges), order: i, origin: c.series[i]?.origin?.link_id })),
    spotlight: { films: spotOf(c.movies), series: spotOf(c.series) },
    complete: c.complete,
  }
}

/** The demo's catalogue, built on first use. */
let demo: Source | undefined
function demoSource(): Source {
  if (demo) return demo
  const series = allSeries()
  demo = {
    filmEntries: browseItems.map((b, i) => ({
      id: b.id,
      title: b.title,
      year: b.year,
      genres: [b.genre],
      qualities: b.badge === '4K' ? ['4K UHD'] : b.badge === 'HDR' ? ['4K UHD', 'HDR'] : [],
      order: i,
    })),
    seriesEntries: series.map((s, i) => ({ id: s.id, title: s.title, year: s.year, genres: s.genres, qualities: qualitiesOf(s.badges), order: i })),
    films: browseItems,
    series,
    spotlight: {
      films: featured.find((f) => f.id === 'm_dune2'),
      series: featured.find((f) => f.id === 'm_mandalorian'),
    },
    complete: true,
  }
  return demo
}

const allQualities = ['4K UHD', 'HDR']

const sorts = ['recent', 'title', 'year'] as const
type SortId = (typeof sorts)[number]

type FilterKey = 'q' | 'genre' | 'year' | 'quality' | 'sort' | 'origin'

/** Where titles come from: this server, or a linked one (ADR 0050). */
type OriginChoice = { id: string; label: string }

/** The linked servers whose titles this account sees: from the links, each read for itself (not from the whole catalogue). */
function useOrigins(): OriginChoice[] {
  const on = useServerSession().state === 'signed_in'
  const origins = useResourceIf(on, sharedOriginsResource).data
  return useMemo(() => (origins ?? []).map((o) => ({ id: o.id, label: t.account.links.card.sharedBy(o.name) })), [origins])
}

/** The first cards rise in a cascade; the others (mounted while scrolling) show as they are. */
const cascade = (n: number) => (i: number): CSSProperties => (i < n ? ({ '--i': i } as CSSProperties) : { animation: 'none' })

/* ---------- Series card: wide, information on the card ---------- */
function SeriesCard({ s }: { s: TitleDetail }) {
  const next = s.seasons?.flatMap((se) => se.episodes.map((e) => ({ se: se.n, e }))).find((x) => x.e.progress !== undefined && x.e.progress < 1)
  return (
    <Link to={titlePath(s.id)} viewTransition className={styles.seriesCard} {...pointer} onClick={(e) => markCardArt(e.currentTarget, s.id)}>
        <span className={styles.seriesMedia} data-shared-art>
          <Photo
            name={s.backdrop}
            kind={s.backdropKind ?? 'backdrop'}
            // i18n-ignore: CSS
            sizes="(min-width: 1600px) 520px, 40vw"
            fallback={s.artwork}
            focusX={s.focusX}
            focusY={0.25}
            className={styles.seriesArt}
          />
        </span>
        <span className={styles.seriesShade} />
        <span className={styles.seriesBadges}>
          {s.badges
            .filter((b) => b !== '5.1')
            .slice(0, 2)
            .map((b) => (
              <TechBadge key={b} value={b} />
            ))}
        </span>
        <span className={styles.seriesBody}>
          {s.logo ? <span className={styles.srOnly}>{s.title}</span> : <span className={styles.seriesTitle}>{s.title}</span>}
          {s.logo && <img {...mediaSrc(s.logo, 'logo')} sizes="220px" alt="" className={styles.seriesLogo} decoding="async" />}
          <span className={styles.seriesMeta}>
            {[s.year || '', s.genres.join(', '), s.extent].filter(Boolean).join(' · ')}
          </span>
          {next && (
            <span className={styles.seriesNext}>
              <span className={styles.seriesBar}>
                <span style={{ transform: `scaleX(${next.e.progress})` }} />
              </span>
              {t.catalog.browse.nextEpisode(next.se, next.e.n, s.resume ? formatLeft(s.resume.remainingMin) : undefined)}
            </span>
          )}
        </span>
    </Link>
  )
}

/* ---------- Sticky toolbar: genres, quality, search, sort ---------- */
function Toolbar({
  genres,
  qualities,
  origins,
  params,
  setParam,
}: {
  genres: string[]
  qualities: string[]
  origins: OriginChoice[]
  params: URLSearchParams
  setParam: (key: FilterKey, value: string | null, replace?: boolean) => void
}) {
  const bar = useRef<HTMLDivElement>(null)
  const sentinel = useRef<HTMLDivElement>(null)
  const [stuck, setStuck] = useState(false)
  const genre = params.get('genre') ?? ''
  const quality = params.get('quality')
  const sort = (params.get('sort') as SortId | null) ?? 'recent'
  const pill = useSlidingIndicator(bar, '[aria-pressed="true"][data-genre]', genre)

  // The bar gains its floating ground only once it sticks under the top edge.
  useEffect(() => {
    const el = sentinel.current
    if (!el) return
    const io = new IntersectionObserver(([e]) => setStuck(!e.isIntersecting), { rootMargin: '-17px 0px 0px 0px' })
    io.observe(el)
    return () => io.disconnect()
  }, [])

  return (
    <>
      <div ref={sentinel} className={styles.sentinel} aria-hidden="true" />
      <div className={styles.toolbar} data-stuck={stuck || undefined}>
        <div className={styles.genres} ref={bar} role="group" aria-label={t.catalog.browse.genres} hidden={genres.length < 2 && !genre}>
          <span className={styles.genrePill} style={pill} aria-hidden="true" />
          {['', ...genres].map((g) => (
            <button
              key={g || 'all'}
              data-genre
              aria-pressed={genre === g}
              className={styles.genre}
              onClick={() => setParam('genre', g || null)}
            >
              {g || t.catalog.browse.allGenres}
            </button>
          ))}
        </div>

        {qualities.length > 0 && <span className={styles.divider} aria-hidden="true" />}

        <div className={styles.qualities} role="group" aria-label={t.catalog.browse.quality} hidden={qualities.length === 0}>
          {qualities.map((q) => (
            <button
              key={q}
              aria-pressed={quality === q}
              className={styles.quality}
              onClick={() => setParam('quality', quality === q ? null : q)}
            >
              {q}
            </button>
          ))}
        </div>

        <div className={styles.tools}>
          {origins.length > 0 && (
            <label className={styles.sort}>
              <Link2 size={15} aria-hidden="true" />
              <select value={params.get('origin') ?? ''} onChange={(e) => setParam('origin', e.target.value || null)} aria-label={t.account.links.browse.origin}>
                <option value="">{t.account.links.browse.all}</option>
                <option value="mine">{t.account.links.browse.mine}</option>
                {origins.map((o) => (
                  <option key={o.id} value={o.id}>
                    {o.label}
                  </option>
                ))}
              </select>
            </label>
          )}
          <label className={styles.search}>
            <Search size={16} aria-hidden="true" />
            <input
              type="search"
              placeholder={t.catalog.browse.searchPlaceholder}
              value={params.get('q') ?? ''}
              onChange={(e) => setParam('q', e.target.value || null, true)}
              aria-label={t.catalog.browse.searchLabel}
            />
          </label>
          <label className={styles.sort}>
            <ArrowDownUp size={15} aria-hidden="true" />
            <select value={sort} onChange={(e) => setParam('sort', e.target.value === 'recent' ? null : e.target.value)} aria-label={t.catalog.browse.sort}>
              {sorts.map((s) => (
                <option key={s} value={s}>
                  {t.catalog.browse.sorts[s]}
                </option>
              ))}
            </select>
          </label>
        </div>
      </div>
    </>
  )
}

/** Everything the page draws, whatever filled it: the demo, the server's filtered pages, or the search index. */
type View = {
  /** null while the first answer is awaited. */
  entries: Entry[] | null
  films: Map<string, PosterItem>
  series: Map<string, TitleDetail>
  /** How many titles answer (all pages), and whether more may still be found. */
  count: number
  partial: boolean
  /** The library has nothing of this kind at all (no filter involved). */
  none: boolean
  genres: string[]
  qualities: string[]
  spot?: Spot
  /** More pages behind the grid (the server's filtered reads). */
  more?: { load: () => void; busy: boolean; error: string }
}

type Filters = { q: string; genre: string | null; year: string | null; quality: string | null; sort: SortId; origin: string | null }

function useFilters() {
  const [params, setParams] = useSearchParams()
  const filters: Filters = {
    q: params.get('q') ?? '',
    genre: params.get('genre'),
    year: params.get('year'),
    quality: params.get('quality'),
    sort: (params.get('sort') as SortId | null) ?? 'recent',
    origin: params.get('origin'),
  }
  const setParam = (key: FilterKey, value: string | null, replace = false) => {
    const next = new URLSearchParams(params)
    if (value === null) next.delete(key)
    else next.set(key, value)
    setParams(next, { replace, preventScrollReset: true })
  }
  return { params, filters, setParam }
}

/** Filters and sorts a whole list here: the demo's, or the server's index while searching by title. */
function filterLocally(entries: Entry[], f: Filters) {
  const q = fold(f.q.trim())
  const list = entries.filter(
    (e) =>
      (!q || fold(e.title).includes(q) || e.genres.some((g) => fold(g).includes(q))) &&
      (!f.genre || e.genres.includes(f.genre)) &&
      (!f.year || String(e.year) === f.year) &&
      (!f.quality || e.qualities.includes(f.quality)) &&
      (!f.origin || (f.origin === 'mine' ? !e.origin : e.origin === f.origin)),
  )
  if (f.sort === 'title') return [...list].sort((a, b) => compareText(a.title, b.title))
  if (f.sort === 'year') return [...list].sort((a, b) => b.year - a.year)
  return list
}

/** Choices that change something: a genre or quality some titles have, plus the one chosen (so it can be removed). */
function localChoices(entries: Entry[], f: Filters, complete: boolean) {
  const genres = [...new Set(entries.flatMap((e) => e.genres))].sort(compareText)
  const qualities = allQualities.filter((q) => {
    const n = entries.filter((e) => e.qualities.includes(q)).length
    return f.quality === q || (n > 0 && (n < entries.length || !complete))
  })
  return { genres, qualities }
}

function sourceView(src: Source, kind: CatalogueKind, f: Filters): View {
  const all = kind === 'films' ? src.filmEntries : src.seriesEntries
  const shown = filterLocally(all, f)
  return {
    entries: shown,
    films: new Map(src.films.map((x) => [x.id, x])),
    series: new Map(src.series.map((x) => [x.id, x])),
    count: shown.length,
    partial: !src.complete,
    none: all.length === 0 && src.complete,
    ...localChoices(all, f, src.complete),
    spot: src.spotlight[kind],
  }
}

/** The page's kind, as the server names it. */
const apiKind: Record<CatalogueKind, CatalogKind> = { films: 'movie', series: 'series' }
// i18n-ignore: API values
const apiSort: Record<SortId, BrowseFilters['sort']> = { recent: 'added_desc', title: 'title_asc', year: 'year_desc' }
const qualityToApi: Record<string, '2160p' | 'hdr'> = { '4K UHD': '2160p', HDR: 'hdr' }
const qualityFromApi: Record<'2160p' | 'hdr', string> = { '2160p': '4K UHD', hdr: 'HDR' }

/** On a server, without a title search: the server filters, sorts, counts and pages. */
function useServerView(kind: CatalogueKind, f: Filters): View {
  const filters: BrowseFilters = {
    kind: apiKind[kind],
    genre: f.genre,
    year: f.year ? Number(f.year) || null : null,
    quality: f.quality ? (qualityToApi[f.quality] ?? null) : null,
    origin: f.origin,
    sort: apiSort[f.sort],
  }
  const query = browseQuery(filters)
  const page = useResource(browseResource, query)
  const facets = useResource(facetsResource, browseQuery(filters, false))
  const [more, setMore] = useState<{ busy: boolean; error: string }>({ busy: false, error: '' })

  return useMemo(() => {
    const items = page.data?.items ?? []
    const posters = items.map(toPoster)
    const series = items.map(toSeriesCard)
    const entries = page.data ? items.map((m, i) => ({ id: m.id, title: m.title, year: m.year ?? 0, genres: m.genres ?? [], qualities: [], order: i })) : null
    const filtered = !!(f.genre || f.year || f.quality || f.origin)
    const fc = facets.data
    const genres = [...new Set([...(fc?.genres ?? []).map((g) => g.value), ...(f.genre ? [f.genre] : [])])].sort(compareText)
    const qualities = allQualities.filter((q) => q === f.quality || (fc?.qualities ?? []).some((x) => qualityFromApi[x.value] === q))
    const total = page.data?.total ?? items.length
    return {
      entries,
      films: new Map(posters.map((x) => [x.id, x])),
      series: new Map(series.map((x) => [x.id, x])),
      count: total,
      partial: false,
      none: !!page.data && !filtered && total === 0,
      genres,
      qualities,
      spot: spotOf(items),
      more: page.data?.next_cursor
        ? {
            busy: more.busy,
            error: more.error,
            load: () => {
              if (more.busy) return
              setMore({ busy: true, error: '' })
              browseMore(query).then(
                () => setMore({ busy: false, error: '' }),
                (e) => setMore({ busy: false, error: errorText(e, 'browse') }),
              )
            },
          }
        : undefined,
    }
  }, [page.data, facets.data, f.genre, f.year, f.quality, f.origin, query, more])
}

function ServerBrowse({ kind, title }: { kind: CatalogueKind; title?: string }) {
  const { params, filters, setParam } = useFilters()
  return <BrowseView kind={kind} title={title} view={useServerView(kind, filters)} params={params} filters={filters} setParam={setParam} />
}

/** On a server, searching by title: the whole index of the kind, filtered here (GET /items has no text search). */
function IndexBrowse({ kind, title }: { kind: CatalogueKind; title?: string }) {
  const { params, filters, setParam } = useFilters()
  const catalogue = useServerCatalogue()
  const src = useMemo(() => (catalogue && catalogue !== 'loading' ? serverSource(catalogue) : null), [catalogue])
  const view = src ? sourceView(src, kind, filters) : emptyView
  return <BrowseView kind={kind} title={title} view={view} params={params} filters={filters} setParam={setParam} />
}

function DemoBrowse({ kind, title }: { kind: CatalogueKind; title?: string }) {
  const { params, filters, setParam } = useFilters()
  const view = sourceView(demoSource(), kind, filters)
  return <BrowseView kind={kind} title={title} view={view} params={params} filters={filters} setParam={setParam} />
}

const emptyView: View = { entries: null, films: new Map(), series: new Map(), count: 0, partial: false, none: false, genres: [], qualities: [] }

export function BrowsePage({ kind, title }: { kind: CatalogueKind; title?: string }) {
  const session = useServerSession()
  const [params] = useSearchParams()
  if (session.state === 'checking') return <BrowseView kind={kind} title={title} view={emptyView} params={params} filters={{ q: '', genre: null, year: null, quality: null, sort: 'recent', origin: null }} setParam={() => {}} />
  if (session.state !== 'signed_in') return <DemoBrowse kind={kind} title={title} />
  // Files dropped here go to a library of this kind (ADR 0047).
  return (
    <DropZone kind={kind === 'series' ? 'series' : 'movies'}>
      {params.get('q') ? <IndexBrowse kind={kind} title={title} /> : <ServerBrowse kind={kind} title={title} />}
    </DropZone>
  )
}

function BrowseView({
  kind,
  title,
  view,
  params,
  filters,
  setParam,
}: {
  kind: CatalogueKind
  title?: string
  view: View
  params: URLSearchParams
  filters: Filters
  setParam: (key: FilterKey, value: string | null, replace?: boolean) => void
}) {
  const { pathname } = useLocation()
  const origins = useOrigins()
  const phone = usePhone()
  const session = useServerSession()
  const isAdmin = session.state === 'signed_in' && session.me.role === 'admin'
  const spot = view.spot
  useAmbient(spot?.tint)
  const { q, year, genre, quality, sort } = filters
  const shown = view.entries ?? []
  // A small collection: larger cards, so a handful of titles fills the width instead of a corner.
  const few = shown.length > 0 && shown.length <= (kind === 'films' ? 8 : 4)

  // Only what the toolbar doesn't show stays as removable chips.
  const chips = [
    q && { key: 'q' as const, label: t.catalog.search.quoted(q) },
    year && { key: 'year' as const, label: t.catalog.browse.releasedIn(year) },
  ].filter((c): c is { key: 'q' | 'year'; label: string } => !!c)
  const filtered = !!(q || year || genre || quality)
  const noun = t.catalog.browse.noun[kind](view.count)
  // Cards re-cascade when the result set changes, not on every keystroke's same result.
  const resultKey = `${kind}|${q}|${genre}|${year}|${quality}|${sort}`
  const ready = view.entries !== null

  return (
    <div className={styles.page} style={{ '--ambient': spot?.tint } as CSSProperties} aria-busy={!ready || undefined}>
      <header className={styles.band}>
        <span className={styles.bandArt} aria-hidden="true">
          {spot && (
            <Photo
              name={spot.backdrop}
              kind="backdrop"
              sizes="100vw"
              fallback={spot.artwork}
              focusX={spot.focusX}
              focusY={0.15}
              eager
              className={styles.bandPhoto}
            />
          )}
        </span>
        <span className={styles.bandShade} aria-hidden="true" />
        <div className={styles.bandBody}>
          <h1 className={styles.title}>{title ?? t.catalog.browse.title[kind]}</h1>
          <p className={styles.count}>
            {!ready ? (
              ' '
            ) : (
              <>
                <span className="tabular">
                  {view.count}
                  {view.partial ? '+' : ''}
                </span>{' '}
                {noun}
                {' '}
                {filtered ? t.catalog.browse.match(view.count) : t.catalog.browse.inLibraries}
                {view.partial && <span className={styles.loadingNote}> · {t.catalog.browse.loadingMore}</span>}
              </>
            )}
          </p>
        </div>
        {spot && (
          <Link to={titlePath(spot.id)} viewTransition className={styles.bandCredit}>
            {t.catalog.browse.credit(spot.title)}
          </Link>
        )}
      </header>

      <Toolbar genres={view.genres} qualities={view.qualities} origins={origins} params={params} setParam={setParam} />

      {chips.length > 0 && (
        <div className={styles.chips} aria-label={t.catalog.browse.activeFilters}>
          {chips.map((c) => (
            <button key={c.key} className={styles.chip} onClick={() => setParam(c.key, null)}>
              {c.label}
              <X size={13} aria-hidden="true" />
              <span className={styles.srOnly}>{t.catalog.browse.removeFilter}</span>
            </button>
          ))}
          <Link to={pathname} viewTransition className={styles.clearAll}>
            {t.catalog.browse.clearAll}
          </Link>
        </div>
      )}

      {!ready ? (
        <ul className={kind === 'films' ? styles.grid : styles.seriesGrid} aria-busy="true" aria-label={t.catalog.browse.loading}>
          {Array.from({ length: kind === 'films' ? 18 : 6 }, (_, i) => (
            <li key={i}>
              <Skeleton shape={kind === 'films' ? 'poster' : 'card'} width="100%" />
            </li>
          ))}
        </ul>
      ) : view.none ? (
        <EmptyState
          icon={kind === 'films' ? Clapperboard : Tv}
          title={t.catalog.browse.empty[kind]}
          text={isAdmin ? t.catalog.browse.emptyAdmin : t.catalog.browse.emptyViewer}
          action={
            isAdmin && (
              <Link to="/admin/bibliotheques" viewTransition className={buttonClass('secondary', 'md')}>
                {t.catalog.addLibrary}
              </Link>
            )
          }
        />
      ) : shown.length === 0 ? (
        !view.partial ? (
          <div className={styles.empty}>
            <p className={styles.emptyTitle}>{t.catalog.browse.noMatch}</p>
            <p className={styles.emptyText}>{t.catalog.browse.noMatchHint}</p>
            <Link to={pathname} viewTransition className={styles.ghostLink}>
              {t.catalog.browse.seeAll[kind]}
            </Link>
          </div>
        ) : (
          <p className={styles.emptyText} aria-live="polite">
            {t.catalog.browse.searchingMore}
          </p>
        )
      ) : (
        <>
          {kind === 'films' ? (
            <VirtualGrid
              key={resultKey}
              items={shown}
              keyOf={(e) => e.id}
              className={few && !phone ? styles.gridFew : styles.grid}
              cellClass={styles.cell}
              cellStyle={cascade(14)}
              minItemWidth={phone ? 104 : few ? 220 : 176}
              gapX={phone ? 10 : few ? 22 : 18}
              gapY={phone ? 14 : few ? 26 : 22}
              ratio={1.5}
              // i18n-ignore: CSS
              renderItem={(e) => <PosterCard item={view.films.get(e.id)!} sizes="(min-width: 1600px) 240px, (max-width: 700px) 33vw, 18vw" />}
            />
          ) : (
            <VirtualGrid
              key={resultKey}
              items={shown}
              keyOf={(e) => e.id}
              className={few ? styles.seriesGridFew : styles.seriesGrid}
              cellClass={styles.seriesItem}
              cellStyle={cascade(8)}
              minItemWidth={few ? 560 : 400}
              gapX={18}
              gapY={18}
              ratio={9 / 16}
              renderItem={(e) => <SeriesCard s={view.series.get(e.id)!} />}
            />
          )}
          {view.more && (
            <div className={styles.more}>
              <Sentinel onVisible={view.more.load} />
              {view.more.error && (
                <p className={styles.emptyText} role="alert">
                  {view.more.error}
                </p>
              )}
              <Button variant="secondary" size="md" busy={view.more.busy} onClick={view.more.load}>
                {t.catalog.browse.showMore}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  )
}
