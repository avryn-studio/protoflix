import { Hand, Search, SearchX } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { browseQuery, browseResource, facetsResource, searchPage, searchResource } from '../../api/resources/catalog'
import type { Collection, GenreHit, PersonHit } from '../../api/resources/catalog'
import { Photo } from '../../components/Photo'
import { initials, sagaPath } from '../credits/paths'
import { Sentinel } from '../../components/Sentinel'
import { errorText } from '../../api/errors'
import { put, useResourceIf } from '../../api/store'
import { PosterCard } from '../../components/PosterCard'
import type { PosterItem } from '../../components/PosterCard'
import { browseItems } from '../../data/mock'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Segmented } from '../../design/primitives/Segmented'
import { Skeleton } from '../../design/primitives/Skeleton'
import { useActiveModules } from '../../lib/catalog'
import { artFor, tintFor, toPoster, useOnServer } from '../../lib/library'
import type { ApiItem } from '../../lib/library'
import { usePageTitle } from '../../lib/title'
import { t } from '../../i18n'
import styles from './SearchPage.module.css'

/*
 * Every result of a search (frontend.md §4.1), where the bubble's "Tous les
 * résultats" leads. The query lives in the address (?q=), so a search can
 * be shared, reloaded and gone back to.
 */

type Kind = 'all' | 'movie' | 'series' | 'personal_video'

/** Accent- and case-insensitive form, so "ecran" finds "Écran" (the demo's own search). */
const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()

type Result = { poster: PosterItem; kind: Exclude<Kind, 'all'> }

const kindOf = (it: ApiItem): Exclude<Kind, 'all'> => (it.kind === 'series' ? 'series' : it.kind === 'personal_video' ? 'personal_video' : 'movie')

export function SearchPage() {
  const [params, setParams] = useSearchParams()
  const q = (params.get('q') ?? '').trim()
  const [text, setText] = useState(q)
  const [kind, setKind] = useState<Kind>('all')
  const input = useRef<HTMLInputElement>(null)
  usePageTitle(q ? t.catalog.searchPage.tabTitleFor(q) : t.catalog.searchPage.title)

  // The address follows the field, a moment after typing stops (one history entry per search).
  useEffect(() => {
    const next = text.trim()
    if (next === q) return
    const timer = window.setTimeout(() => {
      setParams(next ? { q: next } : {}, { replace: true })
      setKind('all')
    }, 250)
    return () => window.clearTimeout(timer)
  }, [text, q, setParams])

  // Back and forward change the address: the field follows (adjusted while rendering, not in an effect).
  const [seenQ, setSeenQ] = useState(q)
  if (seenQ !== q) {
    setSeenQ(q)
    if (text.trim() !== q) setText(q)
  }

  useEffect(() => {
    if (!q) input.current?.focus()
  }, [q])

  const onServer = useOnServer()
  return (
    <div className={styles.page}>
      <header className={styles.head}>
        <h1 className={styles.title}>{t.catalog.searchPage.title}</h1>
        <label className={styles.field}>
          <Search size={20} aria-hidden="true" className={styles.fieldIcon} />
          <span className={styles.srOnly}>{t.catalog.searchPage.label}</span>
          <input
            ref={input}
            type="search"
            className={styles.input}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t.catalog.searchPage.placeholder}
            enterKeyHint="search"
            maxLength={200}
          />
        </label>
      </header>

      {!q && onServer ? (
        <Idle />
      ) : !q ? (
        <EmptyState icon={Search} title={t.catalog.searchPage.idleTitle} text={t.catalog.searchPage.idleText} />
      ) : onServer ? (
        <ServerResults q={q} kind={kind} setKind={setKind} />
      ) : (
        <DemoResults q={q} kind={kind} setKind={setKind} />
      )}
    </div>
  )
}

type ResultsProps = { q: string; kind: Kind; setKind: (k: Kind) => void }

function ServerResults({ q, kind, setKind }: ResultsProps) {
  const snap = useResourceIf(true, searchResource, q)
  const [more, setMore] = useState<'idle' | 'busy' | string>('idle')
  const page = snap.data
  const results = useMemo(() => (page?.items ?? []).map((it) => ({ poster: toPoster(it), kind: kindOf(it) })), [page])

  const loadMore = async () => {
    if (!page?.next_cursor || more === 'busy') return
    setMore('busy')
    try {
      const next = await searchPage(q, page.next_cursor)
      // The people, sagas and genres come with the first page only: kept as they were.
      put(searchResource, [q], { ...page, items: [...page.items, ...next.items], next_cursor: next.next_cursor })
      setMore('idle')
    } catch (e) {
      setMore(errorText(e, 'general'))
    }
  }

  if (!page && snap.status !== 'error') return <ResultsSkeleton />
  if (snap.status === 'error' && !page) {
    return <EmptyState icon={SearchX} title={t.catalog.searchPage.failed} text={errorText(snap.error, 'general')} />
  }
  return (
    <Results
      q={q}
      kind={kind}
      setKind={setKind}
      results={results}
      people={page?.people ?? []}
      sagas={page?.sagas ?? []}
      genres={page?.genres ?? []}
      partial={!!page?.next_cursor}
      footer={
        page?.next_cursor && (
          <>
            <Sentinel onVisible={loadMore} />
            {more !== 'idle' && more !== 'busy' && (
              <p className={styles.error} role="alert">
                {more}
              </p>
            )}
            <Button variant="secondary" size="md" busy={more === 'busy'} onClick={loadMore}>
              {t.catalog.searchPage.more}
            </Button>
          </>
        )
      }
    />
  )
}

function DemoResults({ q, kind, setKind }: ResultsProps) {
  const results = useMemo(() => {
    const f = fold(q)
    return browseItems.filter((b) => fold(b.title).includes(f) || fold(b.genre).includes(f)).map((b): Result => ({ poster: b, kind: 'movie' }))
  }, [q])
  return <Results q={q} kind={kind} setKind={setKind} results={results} partial={false} />
}

function Results({
  q,
  kind,
  setKind,
  results,
  people = [],
  sagas = [],
  genres = [],
  partial,
  footer,
}: ResultsProps & { results: Result[]; people?: PersonHit[]; sagas?: Collection[]; genres?: GenreHit[]; partial: boolean; footer?: ReactNode }) {
  const counts = { movie: 0, series: 0, personal_video: 0 }
  for (const r of results) counts[r.kind]++
  // The kinds filter only when it narrows something: two kinds or more among the results.
  const kinds = (Object.keys(counts) as (keyof typeof counts)[]).filter((k) => counts[k] > 0)
  const shown = kind === 'all' ? results : results.filter((r) => r.kind === kind)
  const n = results.length
  const canRequest = useActiveModules().has('requests') // i18n-ignore: module id

  if (n === 0 && people.length === 0 && sagas.length === 0 && genres.length === 0) {
    return (
      <EmptyState
        icon={SearchX}
        title={t.catalog.searchPage.none(q)}
        text={t.catalog.searchPage.noneHint}
        action={
          canRequest ? (
            <RequestLink q={q} variant="contrast" />
          ) : (
            <Link to="/films" viewTransition className={buttonClass('secondary', 'md')}>
              {t.catalog.browseFilms}
            </Link>
          )
        }
      />
    )
  }
  return (
    <>
      {people.length > 0 && <People people={people} />}
      {sagas.length > 0 && <Sagas sagas={sagas} />}
      {genres.length > 0 && <Genres genres={genres} />}
      {n > 0 && (
        <div className={styles.bar}>
          <p className={styles.count} aria-live="polite">
            {n}
            {partial ? '+' : ''} {t.catalog.searchPage.results(n)}
          </p>
          {kinds.length > 1 && (
            <Segmented
              label={t.catalog.searchPage.kind}
              value={kind}
              onChange={setKind}
              options={[{ id: 'all' as Kind, label: t.common.all, count: n }, ...kinds.map((k) => ({ id: k as Kind, label: t.catalog.searchPage.kinds[k], count: counts[k] }))]}
            />
          )}
        </div>
      )}
      <ul className={styles.grid}>
        {shown.map((r, i) => (
          <li key={r.poster.id} className={styles.cell} style={{ '--i': Math.min(i, 18) } as CSSProperties}>
            {/* i18n-ignore: CSS */}
            <PosterCard item={r.poster} sizes="(min-width: 1600px) 240px, 18vw" />
          </li>
        ))}
      </ul>
      {footer && <div className={styles.more}>{footer}</div>}
      {canRequest && (
        <div className={styles.more}>
          <span className={styles.askHint}>{t.catalog.searchPage.requestHint}</span>
          <RequestLink q={q} variant="secondary" />
        </div>
      )}
    </>
  )
}

/** To « Demandes » (ADR 0071), with the words already typed. */
function RequestLink({ q, variant }: { q: string; variant: 'contrast' | 'secondary' }) {
  return (
    <Link to={`/demandes?q=${encodeURIComponent(q)}`} viewTransition className={buttonClass(variant, 'md')}>
      <Hand size={16} aria-hidden="true" />
      {t.catalog.searchPage.request}
    </Link>
  )
}

/** The people a search found: their face and name, a door to their page. */
/*
 * Before any typing (revue V1, 2.10): the genres to browse, the films' then
 * the series' own, and the latest additions, so the page is a way in.
 */
function Idle() {
  const films = useResourceIf(true, facetsResource, browseQuery({ kind: 'movie' }, false))
  const series = useResourceIf(true, facetsResource, browseQuery({ kind: 'series' }, false))
  const latest = useResourceIf(true, browseResource, browseQuery({}))
  const genres = useMemo(() => {
    const out: { name: string; count: number; to: string }[] = []
    const seen = new Set<string>()
    for (const [facets, path] of [
      [films.data, '/films'],
      [series.data, '/series'],
    ] as const) {
      for (const g of facets?.genres ?? []) {
        if (seen.has(g.value)) continue
        seen.add(g.value)
        out.push({ name: g.value, count: g.count, to: `${path}?genre=${encodeURIComponent(g.value)}` })
      }
    }
    return out.sort((a, b) => b.count - a.count).slice(0, 18)
  }, [films.data, series.data])
  // Titles with a poster first, as the home picks them (revue V1, 2.1): test files without one come last.
  const posters = useMemo(() => {
    const all = (latest.data?.items ?? []).map(toPoster)
    return [...all.filter((p) => p.poster), ...all.filter((p) => !p.poster)].slice(0, 12)
  }, [latest.data])

  return (
    <>
      <p className={styles.hint}>{t.catalog.searchPage.idleText}</p>
      {genres.length > 0 && (
        <section className={styles.block} aria-labelledby="search-genres">
          <h2 id="search-genres" className={styles.peopleTitle}>
            {t.catalog.searchPage.genres}
          </h2>
          <ul className={styles.genres}>
            {genres.map((g) => (
              <li key={g.name}>
                <Link to={g.to} viewTransition className={styles.genre} aria-label={t.catalog.searchPage.genre(g.name, g.count)}>
                  {g.name}
                  <span className={`${styles.genreCount} tabular`} aria-hidden="true">
                    {g.count}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </section>
      )}
      {(posters.length > 0 || !latest.data) && (
        <section className={styles.block} aria-labelledby="search-latest">
          <h2 id="search-latest" className={styles.peopleTitle}>
            {t.catalog.searchPage.latest}
          </h2>
          {latest.data ? (
            <ul className={styles.grid}>
              {posters.map((p, i) => (
                <li key={p.id} className={styles.cell} style={{ '--i': i } as CSSProperties}>
                  {/* i18n-ignore: CSS */}
                  <PosterCard item={p} sizes="(min-width: 1600px) 240px, 18vw" />
                </li>
              ))}
            </ul>
          ) : (
            <ResultsSkeleton />
          )}
        </section>
      )}
    </>
  )
}

/** The sagas a search found by name: their poster and name, a door to their page. */
function Sagas({ sagas }: { sagas: Collection[] }) {
  const ts = t.catalog.searchPage
  return (
    <section className={styles.people} aria-labelledby="search-sagas">
      <h2 id="search-sagas" className={styles.peopleTitle}>
        {ts.sagas}
      </h2>
      <ul className={styles.peopleList}>
        {sagas.map((s, i) => (
          <li key={s.id} style={{ '--i': i } as CSSProperties}>
            <Link to={sagaPath(s.id)} viewTransition className={styles.person}>
              <span className={styles.face}>
                <Photo name={s.poster_url ?? undefined} kind="poster" sizes="96px" fallback={artFor(s.id)} tint={tintFor(s.id)} absent="veil" className={styles.faceImg} />
                {!s.poster_url && (
                  <span className={styles.faceInitials} aria-hidden="true">
                    {initials(s.name)}
                  </span>
                )}
              </span>
              <span className={styles.personName}>{s.name}</span>
              {s.item_count ? <span className={styles.personWorks}>{ts.personWorks(s.item_count)}</span> : null}
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The genres a search found by name: a door to the films or series of each. */
function Genres({ genres }: { genres: GenreHit[] }) {
  const ts = t.catalog.searchPage
  const links = genres.flatMap((g) => {
    const both = g.movies > 0 && g.series > 0
    return [
      ...(g.movies > 0 ? [{ key: `${g.name}|movie`, name: both ? ts.genreOfKind(g.name, 'movie') : g.name, count: g.movies, to: `/films?genre=${encodeURIComponent(g.name)}` }] : []),
      ...(g.series > 0 ? [{ key: `${g.name}|series`, name: both ? ts.genreOfKind(g.name, 'series') : g.name, count: g.series, to: `/series?genre=${encodeURIComponent(g.name)}` }] : []),
    ]
  })
  return (
    <section className={styles.block} aria-labelledby="search-found-genres">
      <h2 id="search-found-genres" className={styles.peopleTitle}>
        {ts.genresFound}
      </h2>
      <ul className={styles.genres}>
        {links.map((g) => (
          <li key={g.key}>
            <Link to={g.to} viewTransition className={styles.genre} aria-label={ts.genre(g.name, g.count)}>
              {g.name}
              <span className={`${styles.genreCount} tabular`} aria-hidden="true">
                {g.count}
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

function People({ people }: { people: PersonHit[] }) {
  const ts = t.catalog.searchPage
  return (
    <section className={styles.people} aria-labelledby="search-people">
      <h2 id="search-people" className={styles.peopleTitle}>
        {ts.people}
      </h2>
      <ul className={styles.peopleList}>
        {people.map((p, i) => (
          <li key={p.id} style={{ '--i': i } as CSSProperties}>
            <Link to={`/personne/${encodeURIComponent(p.id)}`} viewTransition className={styles.person}>
              <span className={styles.face}>
                <Photo name={p.photo_url ?? undefined} kind="poster" sizes="96px" fallback={artFor(p.id)} tint={tintFor(p.id)} absent="veil" focusY={0.2} className={styles.faceImg} />
                {!p.photo_url && (
                  <span className={styles.faceInitials} aria-hidden="true">
                    {initials(p.name)}
                  </span>
                )}
              </span>
              <span className={styles.personName}>{p.name}</span>
              {p.work_count ? <span className={styles.personWorks}>{ts.personWorks(p.work_count)}</span> : null}
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

function ResultsSkeleton() {
  return (
    <ul className={styles.grid} aria-busy="true" aria-label={t.catalog.searchPage.searching}>
      {Array.from({ length: 12 }, (_, i) => (
        <li key={i}>
          <Skeleton shape="poster" width="100%" />
        </li>
      ))}
    </ul>
  )
}
