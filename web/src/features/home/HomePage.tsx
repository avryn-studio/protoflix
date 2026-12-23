import { lazy, Suspense, useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { featured, resume } from '../../data/mock'
import type { MediaSummary, ResumeEntry } from '../../data/types'
import { useTvAllowed } from '../../lib/catalog'
import { fromContinue, toPoster, toSummary, useHomeCatalogue } from '../../lib/library'
import { continueResource } from '../../api/resources/me'
import { ROW } from '../../api/resources/catalog'
import { useResource, useResourceIf } from '../../api/store'
import { tvLineupResource } from '../../lib/livetv'
import { musicTileResource, toAlbum } from '../../lib/music'
import type { HomeCatalogue } from '../../lib/library'
import { EmptyHome } from './EmptyHome'
import type { LiveTiles } from './CategoryTiles'
import { useAmbient } from '../../lib/ambient'
import { loadConsoleText, t } from '../../i18n'
import { useServerSession } from '../../lib/serverSession'
import { CategoryTiles } from './CategoryTiles'
import { Advised } from './Advised'
import { ContinueWatching } from './ContinueWatching'
import { Hero } from './Hero'
import { RecentlyAdded } from './RecentlyAdded'
import { PosterCard } from '../../components/PosterCard'
import { Shelf } from '../../components/Shelf'

// A small collection's wall: its own chunk, as it brings the playback forecast (serverPlayback) along.
const Collection = lazy(() => import('./Collection').then((m) => ({ default: m.Collection })))
/** Up to this many titles, the home shows the collection as a wall rather than rows (DESIGN_PLAN.md §1, lot 3). */
const COLLECTION_MAX = 16
const HomeSurfaces = lazy(() => import('../surfaces/Placements').then((m) => ({ default: m.HomeSurfaces })))
// The administrator's line to the first steps: the console's code and text, fetched for them only.
const FirstStepsStrip = lazy(() => Promise.all([import('../admin/FirstSteps'), loadConsoleText()]).then(([m]) => ({ default: m.FirstStepsStrip })))
import { Showcase } from './Showcase'
import type { CSSProperties } from 'react'
import styles from './HomePage.module.css'
import { PageLoading } from '../../design/primitives/PageLoading'

export function HomePage() {
  const catalogue = useHomeCatalogue()
  if (catalogue === null) return <Home hero={featured} resume={resume} />
  if (catalogue === 'loading') return <PageLoading shape="hero" />
  return <ServerHome c={catalogue} />
}

/** The home on a real server: its own titles, nothing borrowed from the demo. */
function ServerHome({ c }: { c: HomeCatalogue }) {
  const tv = useTvAllowed()
  // The TV tile's faces: the first channels that have a logo.
  const lineup = useResourceIf(tv, tvLineupResource).data ?? []
  const logos = lineup
    .filter((c) => c.logo)
    .sort((a, b) => a.number - b.number)
    .slice(0, 3)
    .map((c) => ({ id: c.id, logo: c.logo! }))
  const music = useResource(musicTileResource).data
  // Films and episodes alike, the latest activity first.
  const started = (useResource(continueResource).data ?? []).map(fromContinue)
  if (c.counts.movies + c.counts.series + c.counts.personal === 0) return <EmptyHome />
  // Newest first across kinds, among the titles that have a picture: a hero or a showcase of empty
  // grounds looks broken. Without any picture at all, the newest still stand there.
  const lead = (list: typeof c.movies, n: number) => {
    const all = list.map(toSummary)
    const pictured = all.filter((s) => s.backdrop)
    return (pictured.length ? pictured : all).slice(0, n)
  }
  const hero = [...lead(c.movies, 4), ...lead(c.series, 3)].sort((a, b) => Number(!!b.backdrop) - Number(!!a.backdrop)).slice(0, 6)
  // A small collection of its own (a handful of films and series): one composed wall, where every
  // title has its place and says how it will play here, instead of rows left half empty.
  const own = c.counts.movies + c.counts.series
  const collection =
    own >= 2 && own <= COLLECTION_MAX
      ? [...c.movies, ...c.series]
          .filter((it) => !it.origin)
          .map(toSummary)
          .sort((a, b) => Number(!!b.backdrop) - Number(!!a.backdrop))
      : undefined
  return (
    <Home
      hero={hero}
      collection={collection}
      resume={started}
      recent={c.ownMovies.slice(0, ROW).map(toPoster)}
      // What linked servers share: a row each, newest first (ADR 0050).
      shared={c.shared.map((r) => ({ id: r.id, name: r.name, items: r.items.map(toPoster) }))}
      fourK={c.fourK
        .map(toSummary)
        .filter((f) => f.badges.includes('4K UHD') && f.backdrop)
        .slice(0, 8)}
      tiles={{
        films: c.counts.movies,
        series: c.counts.series,
        posters: c.movies.map(toPoster).map((p) => p.poster).filter((p): p is string => !!p),
        stills: c.series.map(toSummary).map((s) => s.backdrop).filter((p): p is string => !!p),
        tv,
        logos,
        music: music && { total: music.total, albums: music.items.map(toAlbum) },
      }}
    />
  )
}

type SharedRow = { id: string; name: string; items: ReturnType<typeof toPoster>[] }

function Home({
  hero,
  resume,
  recent,
  shared = [],
  fourK,
  tiles,
  collection,
}: {
  hero: MediaSummary[]
  /** A small collection: shown as a wall in place of the newest row and the 4K selection. */
  collection?: MediaSummary[]
  resume: ResumeEntry[]
  recent?: ReturnType<typeof toPoster>[]
  shared?: SharedRow[]
  fourK?: MediaSummary[]
  tiles?: LiveTiles
}) {
  const featured = hero
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  const [ambient, setAmbient] = useState(featured[0]?.tint ?? '#0a0a0b')
  const onActiveChange = useCallback((item: MediaSummary) => {
    if (item.tint) setAmbient(item.tint)
  }, [])

  // The tint lives on the root too, so the shell (side rail, search) shares the film's light.
  // It switches instantly: the scene's dissolve masks the change, and animating a
  // custom property here would restyle the whole document on every frame.
  useAmbient(ambient)

  return (
    <div className={styles.page} style={{ '--ambient': ambient } as CSSProperties}>
      <Hero items={featured} onActiveChange={onActiveChange} />
      <div className={styles.below}>
        {/* On a server only: the demo has no other account to hear from. */}
        {tiles && <Advised />}
        {admin && (
          <Suspense fallback={null}>
            <FirstStepsStrip />
          </Suspense>
        )}
        <ContinueWatching items={resume} />
        <CategoryTiles live={tiles} />
        {collection ? (
          <Suspense fallback={null}>
            <Collection items={collection} />
          </Suspense>
        ) : (
          <RecentlyAdded items={recent} />
        )}
        {shared.map((row) => (
          <Shelf key={row.id} title={t.account.links.card.sharedBy(row.name)} to={`/films?origin=${encodeURIComponent(row.id)}`} columns={7} minItemWidth={140}>
            {row.items.map((item) => (
              // i18n-ignore: CSS
              <PosterCard key={item.id} item={item} sizes="(min-width: 1400px) 210px, 160px" />
            ))}
          </Shelf>
        ))}
        {!collection && <Showcase title={t.catalog.home.fourK} items={fourK ?? featured.filter((f) => f.badges.includes('4K UHD'))} />}
        {/* The modules' rows (ADR 0030): their own chunk, after the first paint. */}
        <Suspense fallback={null}>
          <HomeSurfaces />
        </Suspense>
        {tiles && (
          // The page ends on what the libraries hold, rather than on its last row.
          <footer className={styles.end}>
            <span className={styles.endMark} aria-hidden="true" />
            <p>
              {t.catalog.home.end}
              {' · '}
              <Link to="/films" viewTransition>
                {t.catalog.home.films(tiles.films)}
              </Link>
              {tiles.series > 0 && (
                <>
                  {' · '}
                  <Link to="/series" viewTransition>
                    {t.catalog.home.series(tiles.series)}
                  </Link>
                </>
              )}
            </p>
          </footer>
        )}
      </div>
    </div>
  )
}
