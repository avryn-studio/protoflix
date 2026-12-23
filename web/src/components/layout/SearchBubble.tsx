import { ArrowRight, ArrowUpRight, Clock, CornerDownLeft, Search, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties, KeyboardEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { accountsResource, jobsResource, librariesResource } from '../../api/resources/admin'
import { useResourceIf } from '../../api/store'
import { adminSessionsResource, toSessionView } from '../../lib/adminSessions'
import { adminShortcuts, demoEntries, memberEntries, sectionEntries, serverEntries } from './adminIndex'
import type { AdminEntry } from './adminIndex'
import { browseItems, featured } from '../../data/mock'
import { titlePath } from '../../lib/routes'
import { api } from '../../lib/api'
import { useActiveModules } from '../../lib/catalog'
import { toPoster, toSummary, useOnServer } from '../../lib/library'
import type { ApiItem } from '../../lib/library'
import { mediaSrc } from '../../lib/media'
import { Blank } from '../Blank'
import { t } from '../../i18n'
import type { ArtworkSpec } from '../../data/types'
import styles from './SearchBubble.module.css'

type Entry = {
  id: string
  title: string
  year: number
  kind: 'movie' | 'series' | 'episode'
  genre: string
  image: { name: string; kind: 'poster' | 'backdrop' }
  /** Drawn in place of the picture when there is none (no metadata provider yet). */
  art: ArtworkSpec
}

const all: Entry[] = [
  ...featured.map((f) => ({
    id: f.id,
    title: f.title,
    year: f.year,
    kind: f.kind === 'series' ? ('series' as const) : ('movie' as const),
    genre: f.genres[0],
    image: { name: f.backdrop ?? '', kind: 'backdrop' as const },
    art: f.artwork,
  })),
  ...browseItems.map((b) => ({
    id: b.id,
    title: b.title,
    year: b.year,
    kind: 'movie' as const,
    genre: b.genre,
    image: { name: b.poster, kind: 'poster' as const },
    art: b.artwork,
  })),
]

/** A server search result, in the bubble's shape. */
function toEntry(it: ApiItem): Entry {
  const s = toSummary(it)
  const poster = toPoster(it).poster
  return {
    id: it.id,
    title: it.title,
    year: it.year ?? 0,
    kind: it.kind === 'series' ? 'series' : it.kind === 'episode' ? 'episode' : 'movie',
    genre: it.genres?.[0] ?? '',
    image: s.backdrop ? { name: s.backdrop, kind: 'backdrop' } : { name: poster ?? '', kind: 'poster' },
    art: s.artwork,
  }
}

/** One entry per title: the featured version (backdrop) wins over the poster one. */
const library = all.filter((e, i) => all.findIndex((o) => o.title === e.title) === i)

// i18n-ignore: the demo catalogue's genre values (filter values)
const genres = ['Science-fiction', 'Action', 'Aventure', 'Animation', 'Drame', 'Thriller']
// i18n-ignore: technical names, filter values
const quality = ['4K UHD', 'HDR', 'Dolby Vision', 'Dolby Atmos']

/** Accent- and case-insensitive form, so "ecran" finds "Écran". */
const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()

function Highlight({ text, query }: { text: string; query: string }) {
  const at = fold(text).indexOf(fold(query))
  if (!query || at < 0) return <>{text}</>
  return (
    <>
      {text.slice(0, at)}
      <mark className={styles.mark}>{text.slice(at, at + query.length)}</mark>
      {text.slice(at + query.length)}
    </>
  )
}

type Props = {
  /** viewer searches the library; admin searches the management console. */
  mode?: 'viewer' | 'admin'
  /** True while the exit animation plays. */
  closing?: boolean
  /** Escape gives the focus back to the search button; a chosen result goes to its page. */
  onClose: (how?: 'escape') => void
  onClosed: () => void
}

export function SearchBubble(props: Props) {
  return props.mode === 'admin' ? <AdminSearch {...props} /> : <ViewerSearch {...props} />
}

function ViewerSearch({ closing, onClose, onClosed }: Props) {
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const onServer = useOnServer()
  // Recent searches are the viewer's own: none to start with on a real server.
  // i18n-ignore: demo data
  const [recents, setRecents] = useState<string[]>(() => (onServer ? [] : ['Dune', 'Christopher Nolan', 'Arcane']))
  const [found, setFound] = useState<{ q: string; list: Entry[] }>({ q: '', list: [] })
  const input = useRef<HTMLInputElement>(null)
  const navigate = useNavigate()

  useEffect(() => {
    input.current?.focus()
  }, [])

  const q = query.trim()
  // On a server, its own search (titles the account may see), a moment after typing stops.
  useEffect(() => {
    if (!onServer || !q) return
    const run = { live: true }
    const timer = window.setTimeout(() => {
      // i18n-ignore: API path
      api<{ items: ApiItem[] }>(`/api/v1/search?q=${encodeURIComponent(q)}&limit=5`)
        .then((page) => run.live && setFound({ q, list: page.items.map(toEntry) }))
        .catch(() => run.live && setFound({ q, list: [] }))
    }, 160)
    return () => {
      run.live = false
      window.clearTimeout(timer)
    }
  }, [q, onServer])
  const demo = useMemo(() => {
    const f = fold(q)
    if (!f || onServer) return []
    return library.filter((e) => fold(e.title).includes(f) || fold(e.genre).includes(f)).slice(0, 5)
  }, [q, onServer])
  const results = onServer ? (found.q === q ? found.list : []) : demo

  // The last row is always "see all results".
  const rows = results.length + (q ? 1 : 0)

  // A title opens its page, everything else the catalogue; then the bubble folds away.
  const go = (to: string) => {
    navigate(to, { viewTransition: true })
    onClose()
  }
  const openTitle = (e: Entry) => go(titlePath(e.id))
  // i18n-ignore: route
  const openAll = () => q && go(`/recherche?q=${encodeURIComponent(q)}`)
  const openFilter = (key: 'genre' | 'quality', value: string) => go(`/films?${key}=${encodeURIComponent(value)}`)

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onClose('escape')
      return
    }
    if (!rows) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActive((i) => (i + 1) % rows)
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((i) => (i - 1 + rows) % rows)
    }
    if (e.key === 'Enter') {
      e.preventDefault()
      if (active < results.length) openTitle(results[active])
      else openAll()
    }
  }

  const listId = 'search-results'

  return (
    <div
      className={styles.bubble}
      role="dialog"
      aria-label={t.catalog.search.dialog}
      data-closing={closing || undefined}
      onKeyDown={onKeyDown}
      onAnimationEnd={(e) => {
        if (closing && e.target === e.currentTarget) onClosed()
      }}
    >
      <div className={styles.field}>
        <Search size={18} strokeWidth={2} className={styles.fieldIcon} aria-hidden="true" />
        <input
          ref={input}
          type="search"
          placeholder={t.catalog.search.placeholder}
          aria-label={t.catalog.search.label}
          aria-controls={listId}
          aria-activedescendant={rows ? `${listId}-${active}` : undefined}
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
        />
        {query ? (
          <button
            className={styles.clear}
            onClick={() => {
              setQuery('')
              input.current?.focus()
            }}
            aria-label={t.catalog.search.clear}
          >
            <X size={15} aria-hidden="true" />
          </button>
        ) : (
          <kbd className={styles.kbd}>/</kbd>
        )}
      </div>

      <div className={styles.body}>
        {!q && (
          <div className={styles.idle} key="idle">
            {recents.length > 0 && (
              <section className={styles.section}>
                <h3 className={styles.heading}>{t.catalog.search.recents}</h3>
                <ul className={styles.recents}>
                  {recents.map((r, i) => (
                    <li key={r} style={{ '--i': i } as CSSProperties} className={styles.recentRow}>
                      <button className={styles.recent} onClick={() => setQuery(r)}>
                        <Clock size={15} aria-hidden="true" />
                        <span>{r}</span>
                      </button>
                      <button
                        className={styles.forget}
                        aria-label={t.catalog.search.forget(r)}
                        onClick={() => setRecents((list) => list.filter((x) => x !== r))}
                      >
                        <X size={14} aria-hidden="true" />
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {!onServer && (
            <section className={styles.section}>
              <h3 className={styles.heading}>{t.catalog.search.genres}</h3>
              <div className={styles.chips}>
                {genres.map((g, i) => (
                  <button
                    key={g}
                    className={styles.chip}
                    style={{ '--i': i + 3 } as CSSProperties}
                    onClick={() => openFilter('genre', g)}
                  >
                    {g}
                  </button>
                ))}
              </div>
            </section>
            )}
            <section className={styles.section}>
              <h3 className={styles.heading}>{t.catalog.search.quality}</h3>
              <div className={styles.chips}>
                {quality.map((v, i) => (
                  <button
                    key={v}
                    className={`${styles.chip} ${styles.chipTech}`}
                    style={{ '--i': i + 6 } as CSSProperties}
                    onClick={() => openFilter('quality', v)}
                  >
                    {v}
                  </button>
                ))}
              </div>
            </section>
          </div>
        )}

        {q && (
          <ul id={listId} className={styles.results} role="listbox" aria-label={t.catalog.search.results} key="results">
            {results.length > 0 && <li className={styles.resultsHeading} role="presentation">{t.catalog.search.titles}</li>}
            {results.map((r, i) => (
              <li
                key={r.id}
                id={`${listId}-${i}`}
                role="option"
                aria-selected={i === active}
                className={styles.result}
                data-active={i === active || undefined}
                onPointerEnter={() => setActive(i)}
                onClick={() => openTitle(r)}
                style={{ '--i': i } as CSSProperties}
              >
                <span className={styles.thumb} data-kind={r.image.kind}>
                  {r.image.name ? (
                    <img {...mediaSrc(r.image.name, r.image.kind)} sizes="48px" alt="" decoding="async" />
                  ) : (
                    <Blank icon={null} />
                  )}
                </span>
                <span className={styles.resultText}>
                  <span className={styles.resultTitle}>
                    <Highlight text={r.title} query={q} />
                  </span>
                  <span className={styles.resultMeta}>
                    {[t.catalog.kinds[r.kind], r.genre, r.year || ''].filter(Boolean).join(' · ')}
                  </span>
                </span>
                <ArrowUpRight size={16} className={styles.go} aria-hidden="true" />
              </li>
            ))}
            {results.length === 0 && (
              <li className={styles.empty} role="presentation">
                {t.catalog.search.noMatch(q)}
                <span>{t.catalog.search.noMatchHint}</span>
              </li>
            )}
            <li
              id={`${listId}-${results.length}`}
              role="option"
              aria-selected={active === results.length}
              className={styles.all}
              data-active={active === results.length || undefined}
              onPointerEnter={() => setActive(results.length)}
              onClick={openAll}
            >
              <Search size={15} aria-hidden="true" />
              <span>
                {t.catalog.search.allResults} <strong>{t.catalog.search.quoted(q)}</strong>
              </span>
              <ArrowRight size={16} className={styles.go} aria-hidden="true" />
            </li>
          </ul>
        )}
      </div>

      <footer className={styles.foot} aria-hidden="true">
        <span>
          <kbd>↑</kbd>
          <kbd>↓</kbd> {t.catalog.search.keys.browse}
        </span>
        <span>
          <kbd>
            <CornerDownLeft size={11} />
          </kbd>{' '}
          {t.catalog.search.keys.open}
        </span>
        <span>
          <kbd>{t.catalog.search.keys.esc}</kbd> {t.catalog.search.keys.close}
        </span>
      </footer>
    </div>
  )
}

/**
 * Search, re-cast for the management console: sections, libraries and
 * sources, live sessions, jobs and server parts, grouped by kind.
 */
function AdminSearch({ closing, onClose, onClosed }: Props) {
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  const navigate = useNavigate()

  useEffect(() => {
    input.current?.focus()
  }, [])

  const q = query.trim()
  // On a server, its own libraries, jobs, sessions and accounts (the data layer, already read by the console).
  const onServer = useOnServer()
  const libs = useResourceIf(onServer, librariesResource).data
  const jobs = useResourceIf(onServer, jobsResource).data
  const plays = useResourceIf(onServer, adminSessionsResource).data
  const accounts = useResourceIf(onServer, accountsResource).data
  const mods = [...useActiveModules()].join(' ')
  const live = useMemo(
    () => (onServer ? { libraries: libs ?? [], jobs: jobs ?? [], sessions: (plays ?? []).map(toSessionView), accounts: accounts ?? [] } : null),
    [onServer, libs, jobs, plays, accounts],
  )
  const results = useMemo(() => {
    const f = fold(q)
    if (!f) return []
    const sections = sectionEntries.filter((e) => !e.module || (live && mods.split(' ').includes(e.module)))
    const index = live ? [...sections, ...serverEntries(live)] : [...sections, ...demoEntries(), ...memberEntries()]
    return index.filter((e) => fold(e.title).includes(f) || fold(e.meta).includes(f)).slice(0, 8)
  }, [q, live, mods])

  // Group in index order, keeping one flat order for the keyboard.
  const groups = useMemo(() => {
    const map = new Map<string, AdminEntry[]>()
    for (const r of results) map.set(r.group, [...(map.get(r.group) ?? []), r])
    return [...map.entries()]
  }, [results])
  const flat = groups.flatMap(([, rows]) => rows)

  const go = (to: string) => {
    navigate(to, { viewTransition: true })
    onClose()
  }

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onClose('escape')
      return
    }
    if (!flat.length) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActive((i) => (i + 1) % flat.length)
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((i) => (i - 1 + flat.length) % flat.length)
    }
    if (e.key === 'Enter') {
      e.preventDefault()
      go(flat[active].to)
    }
  }

  const listId = 'admin-search-results'
  const indexOf = (r: AdminEntry) => flat.indexOf(r)

  return (
    <div
      className={styles.bubble}
      role="dialog"
      aria-label={t.catalog.search.admin.dialog}
      data-closing={closing || undefined}
      onKeyDown={onKeyDown}
      onAnimationEnd={(e) => {
        if (closing && e.target === e.currentTarget) onClosed()
      }}
    >
      <div className={styles.field}>
        <Search size={18} strokeWidth={2} className={styles.fieldIcon} aria-hidden="true" />
        <input
          ref={input}
          type="search"
          placeholder={t.catalog.search.admin.placeholder}
          aria-label={t.catalog.search.admin.label}
          aria-controls={listId}
          aria-activedescendant={flat.length ? `${listId}-${active}` : undefined}
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
        />
        {query ? (
          <button
            className={styles.clear}
            onClick={() => {
              setQuery('')
              input.current?.focus()
            }}
            aria-label={t.catalog.search.clear}
          >
            <X size={15} aria-hidden="true" />
          </button>
        ) : (
          <kbd className={styles.kbd}>/</kbd>
        )}
      </div>

      <div className={styles.body}>
        {!q && (
          <div className={styles.idle} key="idle">
            <section className={styles.section}>
              <h3 className={styles.heading}>{t.catalog.search.admin.shortcuts}</h3>
              <ul className={styles.recents}>
                {adminShortcuts.map(({ label, to, icon: Icon }, i) => (
                  <li key={label} style={{ '--i': i } as CSSProperties} className={styles.recentRow}>
                    <button className={styles.recent} onClick={() => go(to)}>
                      <Icon size={15} aria-hidden="true" />
                      <span>{label}</span>
                      <ArrowRight size={15} className={styles.goAlways} aria-hidden="true" />
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          </div>
        )}

        {q && (
          <ul id={listId} className={styles.results} role="listbox" aria-label={t.catalog.search.results} key="results">
            {groups.map(([group, rows]) => (
              <li key={group} role="presentation" className={styles.group}>
                <span className={styles.resultsHeading}>{group}</span>
                <ul role="presentation" className={styles.groupList}>
                  {rows.map((r) => {
                    const i = indexOf(r)
                    const Icon = r.icon
                    return (
                      <li
                        key={r.id}
                        id={`${listId}-${i}`}
                        role="option"
                        aria-selected={i === active}
                        className={styles.result}
                        data-active={i === active || undefined}
                        onPointerEnter={() => setActive(i)}
                        onClick={() => go(r.to)}
                        style={{ '--i': i } as CSSProperties}
                      >
                        <span className={styles.iconBox} data-warn={r.warn || undefined}>
                          <Icon size={17} strokeWidth={1.8} aria-hidden="true" />
                        </span>
                        <span className={styles.resultText}>
                          <span className={styles.resultTitle}>
                            <Highlight text={r.title} query={q} />
                          </span>
                          <span className={styles.resultMeta}>{r.meta}</span>
                        </span>
                        <ArrowUpRight size={16} className={styles.go} aria-hidden="true" />
                      </li>
                    )
                  })}
                </ul>
              </li>
            ))}
            {flat.length === 0 && (
              <li className={styles.empty} role="presentation">
                {t.catalog.search.admin.noMatch(q)}
                <span>{t.catalog.search.admin.noMatchHint}</span>
              </li>
            )}
          </ul>
        )}
      </div>

      <footer className={styles.foot} aria-hidden="true">
        <span>
          <kbd>↑</kbd>
          <kbd>↓</kbd> {t.catalog.search.keys.browse}
        </span>
        <span>
          <kbd>
            <CornerDownLeft size={11} />
          </kbd>{' '}
          {t.catalog.search.keys.open}
        </span>
        <span>
          <kbd>{t.catalog.search.keys.esc}</kbd> {t.catalog.search.keys.close}
        </span>
      </footer>
    </div>
  )
}
