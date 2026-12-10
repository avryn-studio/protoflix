import { CloudOff, Download, Heart, Layers, UserRound } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { browseMore, browseQuery, browseResource, collectionResource, personResource, wishesApi, wishesResource } from '../../api/resources/catalog'
import type { CollectionPart, Person as PersonData } from '../../api/resources/catalog'
import { errorText } from '../../api/errors'
import { invalidate, useResource } from '../../api/store'
import { Photo } from '../../components/Photo'
import { PosterCard } from '../../components/PosterCard'
import { Sentinel } from '../../components/Sentinel'
import { VirtualGrid } from '../../components/VirtualGrid'
import { Button } from '../../design/primitives/Button'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { buttonClass } from '../../design/primitives/buttonClass'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Skeleton } from '../../design/primitives/Skeleton'
import { formatDate, t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { useAmbient } from '../../lib/ambient'
import { artFor, tintFor, toPoster, toSummary } from '../../lib/library'
import { usePhone } from '../../lib/phone'
import { useMe, useServerSession } from '../../lib/serverSession'
import { useActiveModules } from '../../lib/catalog'
import { usePageTitle } from '../../lib/title'
import { NotFoundPage } from '../misc/NotFoundPage'
import { initials } from './paths'
import styles from './CreditsPages.module.css'

/*
 * A person's page (/personne/:id) and a saga's page (/saga/:id): who or what
 * it is, then every work of theirs the account may see, as the Films grid
 * draws it. Only on a real server: the demo has no people or sagas.
 */

// i18n-ignore: CSS
const POSTER_SIZES = '(min-width: 1600px) 240px, 18vw'

/** The first cards rise in a cascade; the others (mounted while scrolling) show as they are. */
const cascade = (i: number): CSSProperties => (i < 14 ? ({ '--i': i } as CSSProperties) : { animation: 'none' })

const notFound = (e: unknown) => e instanceof ApiError && e.status === 404

/** The works of one person or one saga: first page at once, more as the grid scrolls (or on the button). */
function useWorks(query: string) {
  const page = useResource(browseResource, query)
  const [more, setMore] = useState({ busy: false, error: '' })
  const posters = useMemo(() => (page.data?.items ?? []).map(toPoster), [page.data])
  const load = () => {
    if (more.busy) return
    setMore({ busy: true, error: '' })
    browseMore(query).then(
      () => setMore({ busy: false, error: '' }),
      (e) => setMore({ busy: false, error: errorText(e, 'browse') }),
    )
  }
  return {
    page,
    posters,
    total: page.data ? (page.data.total ?? page.data.items.length) : null,
    more: page.data?.next_cursor ? { ...more, load } : undefined,
  }
}

function Works({ works, label, noteOf }: { works: ReturnType<typeof useWorks>; label: string; noteOf?: (id: string) => string | undefined }) {
  const { page, more } = works
  const phone = usePhone()
  const posters = useMemo(() => (noteOf ? works.posters.map((p) => ({ ...p, note: noteOf(p.id) })) : works.posters), [works.posters, noteOf])
  if (!page.data) {
    if (page.status === 'error') return <Failed error={page.error} retry={page.refresh} />
    return <PosterSkeletons />
  }
  if (posters.length === 0) return <EmptyState icon={Layers} title={t.title.noWorks} />
  return (
    <section aria-label={label}>
      <VirtualGrid
        items={posters}
        keyOf={(p) => p.id}
        label={label}
        className={styles.grid}
        cellClass={styles.cell}
        cellStyle={cascade}
        minItemWidth={phone ? 104 : 176}
        gapX={phone ? 10 : 18}
        gapY={phone ? 14 : 22}
        ratio={1.5}
        // i18n-ignore: CSS
        renderItem={(p) => <PosterCard item={p} sizes="(min-width: 1600px) 240px, 18vw" />}
      />
      {more && (
        <div className={styles.more}>
          <Sentinel onVisible={more.load} />
          {more.error && (
            <p className={styles.error} role="alert">
              {more.error}
            </p>
          )}
          <Button variant="secondary" size="md" busy={more.busy} onClick={more.load}>
            {t.catalog.browse.showMore}
          </Button>
        </div>
      )}
    </section>
  )
}

function PosterSkeletons() {
  return (
    <ul className={styles.skeletons} aria-busy="true" aria-label={t.common.loading}>
      {Array.from({ length: 12 }, (_, i) => (
        <li key={i}>
          <Skeleton shape="poster" width="100%" />
        </li>
      ))}
    </ul>
  )
}

/** A way back: the previous page when there is one, else the films. */
function BackAction() {
  const navigate = useNavigate()
  const canGoBack = typeof window !== 'undefined' && ((window.history.state as { idx?: number } | null)?.idx ?? 0) > 0
  return canGoBack ? (
    <Button variant="secondary" size="md" onClick={() => navigate(-1)}>
      {t.common.back}
    </Button>
  ) : (
    <Link to="/films" viewTransition className={buttonClass('secondary', 'md')}>
      {t.catalog.browseFilms}
    </Link>
  )
}

/** The server did not answer (not a 404): said calmly, with a retry. */
function Failed({ error, retry }: { error: unknown; retry: () => void }) {
  return (
    <EmptyState
      icon={CloudOff}
      title={t.title.failedTitle}
      text={errorText(error, 'catalog')}
      action={
        <Button variant="secondary" size="md" onClick={() => retry()}>
          {t.common.retry}
        </Button>
      }
    />
  )
}

/** Nobody (or nothing) visible here: the server answers 404 when the account sees none of the works. */
function Missing({ icon, title, text }: { icon: LucideIcon; title: string; text: string }) {
  return (
    <div className={styles.missing}>
      <EmptyState icon={icon} title={title} text={text} action={<BackAction />} />
    </div>
  )
}

/** Only with a session: the demo shows its not-found page. */
function OnServer({ children }: { children: ReactNode }) {
  const session = useServerSession()
  if (session.state === 'checking') {
    return (
      <div className={styles.page} aria-busy="true">
        <div className={styles.head}>
          <Skeleton shape="line" width="40%" height={40} />
        </div>
        <PosterSkeletons />
      </div>
    )
  }
  if (session.state !== 'signed_in') return <NotFoundPage />
  return children
}

/* ---------- A person ---------- */

export function PersonPage() {
  const { id = '' } = useParams()
  return (
    <OnServer>
      <Person key={id} id={id} />
    </OnServer>
  )
}

/** What a person did on each work: the character they played, or their role in words. */
function rolesByWork(p: PersonData | undefined) {
  const tp = t.title.person
  const by = new Map<string, string[]>()
  for (const c of p?.credits ?? []) {
    const word = c.role === 'actor' && c.character ? c.character : tp.roles[c.role]
    if (!word) continue
    const list = by.get(c.item_id) ?? []
    if (!list.includes(word)) list.push(word)
    by.set(c.item_id, list)
  }
  return by
}

/** Their roles across the works, the most frequent first: « Interprète · Création ». */
function rolesOf(p: PersonData) {
  const n = new Map<string, number>()
  for (const c of p.credits ?? []) n.set(c.role, (n.get(c.role) ?? 0) + 1)
  return [...n.entries()]
    .sort((a, b) => b[1] - a[1])
    .map(([r]) => t.title.person.roles[r])
    .filter(Boolean)
}

/** A day written AAAA-MM-JJ, said in the language shown; read at noon so no time zone moves it. */
const day = (d: string) => formatDate(`${d}T12:00:00`)

function Person({ id }: { id: string }) {
  const person = useResource(personResource, id)
  const works = useWorks(browseQuery({ person: id }))
  const p = person.data
  usePageTitle(p?.name)
  const [open, setOpen] = useState(false)
  const notes = useMemo(() => rolesByWork(p), [p])
  const noteOf = useCallback((item: string) => notes.get(item)?.join(' · '), [notes])

  if (!p) {
    if (person.status === 'error') {
      return notFound(person.error) ? (
        <Missing icon={UserRound} title={t.title.person.missingTitle} text={t.title.person.missingText} />
      ) : (
        <div className={styles.missing}>
          <Failed error={person.error} retry={person.refresh} />
        </div>
      )
    }
    return (
      <div className={styles.page} aria-busy="true">
        <header className={styles.head}>
          <span className={styles.portrait}>
            <Skeleton shape="poster" width="100%" />
          </span>
          <div className={styles.headBody}>
            <Skeleton shape="line" width={280} height={40} />
            <Skeleton shape="line" width={90} />
          </div>
        </header>
        <PosterSkeletons />
      </div>
    )
  }

  return (
    <div className={styles.page}>
      <header className={styles.head}>
        <span className={styles.portrait}>
          <Photo name={p.photo_url ?? undefined} kind="poster" sizes="180px" fallback={artFor(p.id)} tint={tintFor(p.id)} absent="veil" focusY={0.2} eager className={styles.photo} />
          {!p.photo_url && (
            <span className={styles.initials} aria-hidden="true">
              {initials(p.name)}
            </span>
          )}
        </span>
        <div className={styles.headBody}>
          <h1 className={styles.name}>{p.name}</h1>
          <p className={`${styles.count} tabular`}>
            {[rolesOf(p).join(' · '), works.total !== null ? t.title.person.works(works.total) : ''].filter(Boolean).join(' — ') || ' '}
          </p>
          {(p.birthday || p.deathday) && (
            <dl className={styles.life}>
              {p.birthday && (
                <div>
                  <dt>{t.title.person.born}</dt>
                  <dd>{p.birthplace ? t.title.person.bornAt(day(p.birthday), p.birthplace) : day(p.birthday)}</dd>
                </div>
              )}
              {p.deathday && (
                <div>
                  <dt>{t.title.person.died}</dt>
                  <dd>{day(p.deathday)}</dd>
                </div>
              )}
            </dl>
          )}
          {p.biography && (
            <div className={styles.bio}>
              <p data-open={open || undefined}>{p.biography}</p>
              {p.biography.length > 320 && (
                <button className={styles.bioToggle} onClick={() => setOpen((v) => !v)} aria-expanded={open}>
                  {open ? t.title.person.readLess : t.title.person.readMore}
                </button>
              )}
            </div>
          )}
        </div>
      </header>
      <Works works={works} label={t.title.person.worksLabel(p.name)} noteOf={noteOf} />
    </div>
  )
}

/* ---------- A saga ---------- */

/**
 * The whole saga in release order: the works here as everywhere (a card that opens them), the
 * others greyed with their poster, so one sees what is missing and where it falls.
 */
/** A saga's missing work: keep it in one's wishes, or look for it to download (V2). */
function AbsentActions({ sagaId, part }: { sagaId: string; part: CollectionPart }) {
  const me = useMe()
  const mods = useActiveModules()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const ts = t.title.saga
  // As the downloads page: an administrator, or an adult allowed to download, with a search module on.
  // i18n-ignore: role names and module id
  const mayDownload = !!me && (me.role === 'admin' || (me.role === 'adult' && !!me.policy.downloads_allowed)) && mods.has('search.torznab')
  const toggle = async () => {
    if (busy) return
    setBusy(true)
    try {
      if (part.wished) await wishesApi.remove(`tmdb-${part.id}`) // i18n-ignore: wish id
      else await wishesApi.add(sagaId, part.id)
      invalidate(collectionResource)
      invalidate(wishesResource)
      toast(part.wished ? ts.unwished(part.title) : ts.wished(part.title))
    } catch (e) {
      toast(errorText(e, 'general'))
    } finally {
      setBusy(false)
    }
  }
  const query = part.year ? `${part.title} ${part.year}` : part.title
  // i18n-ignore: route
  const downloadPath = `/telechargements?q=${encodeURIComponent(query)}`
  return (
    <span className={styles.absentActions}>
      <IconButton size="sm" variant="tone" label={part.wished ? ts.unwish : ts.wish} aria-pressed={!!part.wished} disabled={busy} onClick={toggle}>
        <Heart size={15} aria-hidden="true" fill={part.wished ? 'currentColor' : 'none'} />
      </IconButton>
      {mayDownload && (
        <IconButton size="sm" variant="tone" label={ts.download} onClick={() => navigate(downloadPath)}>
          <Download size={15} aria-hidden="true" />
        </IconButton>
      )}
    </span>
  )
}

function Parts({ sagaId, parts, works, label }: { sagaId: string; parts: CollectionPart[]; works: ReturnType<typeof useWorks>; label: string }) {
  const byId = useMemo(() => new Map(works.posters.map((p) => [p.id, p])), [works.posters])
  if (!works.page.data && works.page.status !== 'error') return <PosterSkeletons />
  return (
    <ul className={styles.parts} aria-label={label}>
      {parts.map((part, i) => {
        const here = part.item_id ? byId.get(part.item_id) : undefined
        return (
          <li key={`${part.item_id ?? part.title}-${i}`} style={cascade(i)} className={styles.part}>
            {here ? (
              <PosterCard item={here} sizes={POSTER_SIZES} />
            ) : (
              <div className={styles.absent}>
                <Photo name={part.poster_url ?? undefined} kind="poster" sizes={POSTER_SIZES} fallback={artFor(part.title)} absent="veil" className={styles.absentArt} />
                <span className={styles.absentText} role="img" aria-label={t.title.saga.absentLabel(part.title, part.year)}>
                  <b aria-hidden="true">{part.title}</b>
                  <small aria-hidden="true">
                    {part.year ? `${part.year} · ` : ''}
                    {part.wished ? t.title.saga.inWishes : t.title.saga.absent}
                  </small>
                </span>
                {part.id && <AbsentActions sagaId={sagaId} part={part} />}
              </div>
            )}
          </li>
        )
      })}
    </ul>
  )
}

export function SagaPage() {
  const { id = '' } = useParams()
  return (
    <OnServer>
      <Saga key={id} id={id} />
    </OnServer>
  )
}

function Saga({ id }: { id: string }) {
  const saga = useResource(collectionResource, id)
  const works = useWorks(browseQuery({ collection: id }))
  const s = saga.data
  const first = works.page.data?.items[0]
  // The page takes the colour of the saga's first work, as a catalogue takes its key art's.
  useAmbient(first ? toSummary(first).tint : undefined)
  usePageTitle(s?.name)

  if (!s) {
    if (saga.status === 'error') {
      return notFound(saga.error) ? (
        <Missing icon={Layers} title={t.title.saga.missingTitle} text={t.title.saga.missingText} />
      ) : (
        <div className={styles.missing}>
          <Failed error={saga.error} retry={saga.refresh} />
        </div>
      )
    }
    return (
      <div className={styles.page} aria-busy="true">
        <header className={styles.band}>
          <div className={styles.bandBody}>
            <Skeleton shape="line" width={120} />
            <Skeleton shape="line" width={360} height={48} />
          </div>
        </header>
        <PosterSkeletons />
      </div>
    )
  }

  return (
    <div className={styles.page}>
      <header className={styles.band}>
        <span className={styles.bandArt} aria-hidden="true">
          <Photo name={s.backdrop_url ?? undefined} kind="backdrop" sizes="100vw" fallback={artFor(s.id)} focusY={0.2} eager />
        </span>
        <span className={styles.bandShade} aria-hidden="true" />
        <div className={styles.bandBody}>
          <p className={styles.kicker}>{t.title.saga.kicker}</p>
          <h1 className={styles.title}>{s.name}</h1>
          <p className={`${styles.count} tabular`}>
            {s.parts?.length ? t.title.saga.owned(s.parts.filter((x) => x.item_id).length, s.parts.length) : t.title.saga.works(s.item_count)}
          </p>
        </div>
      </header>
      {s.parts?.length ? (
        <Parts sagaId={s.id} parts={s.parts} works={works} label={t.title.saga.worksLabel(s.name)} />
      ) : (
        <Works works={works} label={t.title.saga.worksLabel(s.name)} />
      )}
    </div>
  )
}
