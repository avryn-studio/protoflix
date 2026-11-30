import { Check, ImageOff, ScanSearch, Search } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { catalogResource } from '../../api/resources/catalog'
import { librariesResource, reviewResource } from '../../api/resources/admin'
import type { ReviewCandidate, ReviewEntry } from '../../api/resources/admin'
import { errorText } from '../../api/errors'
import { at, invalidate, mutate, useResource } from '../../api/store'
import { Photo } from '../../components/Photo'
import { Button } from '../../design/primitives/Button'
import { EmptyState } from '../../design/primitives/EmptyState'
import { TextInput } from '../../design/primitives/Field'
import { Skeleton } from '../../design/primitives/Skeleton'
import { toast } from '../../design/primitives/toast'
import { api } from '../../lib/api'
import { titleResource, toPoster } from '../../lib/library'
import { tmdbId } from '../../lib/tmdb'
import styles from './IdentifyPage.module.css'
import { PageHeader } from './ui'
import { t } from '../../i18n'

/*
 * /admin/identifier (lot F6): the titles the server matched below its
 * confidence threshold, each with its candidates. Nothing is applied
 * without the admin: choose a candidate, search the provider (or paste a
 * TMDB id or address), or leave the title as it is (it leaves the queue).
 */

/** A provider image through the server (admin only), at the size it is shown. */
const sized = (url: string, w: number) => `${url}${url.includes('?') ? '&' : '?'}w=${w}`

/** After a decision: the queue, the libraries' counters, the catalogue and the title's page change. */
const touched = () => {
  invalidate(librariesResource)
  invalidate(catalogResource)
  invalidate(titleResource)
}

export function IdentifyPage() {
  const snap = useResource(reviewResource)
  const list = snap.data ?? []
  const ti = t.manage.identify
  return (
    <div className={styles.page}>
      <PageHeader
        title={ti.title}
        description={ti.description}
      />
      {!snap.data && snap.status !== 'error' ? (
        <div className={styles.list} aria-busy="true">
          <Skeleton shape="card" width="100%" count={2} />
        </div>
      ) : snap.status === 'error' && !snap.data ? (
        <EmptyState icon={ScanSearch} title={ti.unavailable} text={errorText(snap.error, 'catalog')} />
      ) : list.length === 0 ? (
        <EmptyState icon={Check} tone="calm" title={ti.nothing} text={ti.nothingText} />
      ) : (
        <ol className={styles.list}>
          {list.map((e, i) => (
            <Entry key={e.item.id} entry={e} order={Math.min(i, 8)} />
          ))}
        </ol>
      )}
    </div>
  )
}

type Found = ReviewCandidate & { original_title?: string }

export function Entry({ entry, order }: { entry: ReviewEntry; order: number }) {
  const it = entry.item
  const poster = toPoster(it)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState('')
  const ti = t.manage.identify

  /** Runs one decision; the entry leaves the queue at once and comes back if the server refuses. */
  const decide = async (key: string, run: () => Promise<unknown>, done: string) => {
    setBusy(key)
    setError('')
    try {
      await mutate(run, { optimistic: [{ target: at(reviewResource), update: (l) => (l as ReviewEntry[]).filter((x) => x.item.id !== it.id) }] })
      touched()
      toast(done)
    } catch (e) {
      setError(errorText(e, 'catalog'))
      setBusy(null)
    }
  }
  const match = (c: { provider?: string; external_id: string }, label: string) =>
    decide(
      c.external_id,
      () => api(`/api/v1/admin/items/${encodeURIComponent(it.id)}/match`, { method: 'POST', body: { provider: c.provider ?? 'tmdb', external_id: c.external_id } }),
      ti.matched(it.title, label),
    )
  const leave = () =>
    decide('leave', () => api(`/api/v1/admin/catalog/review/${encodeURIComponent(it.id)}`, { method: 'DELETE' }), ti.left(it.title))

  return (
    <li className={styles.entry} style={{ '--i': order } as CSSProperties}>
      <div className={styles.what}>
        <span className={styles.poster}>
          <Photo name={poster.poster} kind="poster" sizes="96px" fallback={poster.artwork} className={styles.fill} />
        </span>
        <div className={styles.whatText}>
          <span className={styles.kicker}>{ti.fromFile(ti.kinds[it.kind] ?? ti.titleKind)}</span>
          <b className={styles.title}>{it.title}</b>
          {it.year ? <span className={styles.year}>{it.year}</span> : null}
        </div>
      </div>

      <div className={styles.choices}>
        <p className={styles.choicesHead}>{entry.candidates.length ? ti.candidates : ti.noCandidates}</p>
        {entry.candidates.length > 0 && (
          <ul className={styles.candidates}>
            {entry.candidates.map((c) => (
              <Candidate key={`${c.provider}:${c.external_id}`} c={c} busy={busy} onChoose={() => match(c, `${c.title}${c.year ? ` (${c.year})` : ''}`)} />
            ))}
          </ul>
        )}
        <Searcher entry={entry} busy={busy} onChoose={match} />
        <div className={styles.foot}>
          <Button variant="ghost" size="sm" disabled={!!busy} busy={busy === 'leave'} onClick={leave}>
            {ti.leave}
          </Button>
          <span className={styles.keepHint}>{ti.leaveHint}</span>
        </div>
        {error && (
          <p className={styles.error} role="alert">
            {error}
          </p>
        )}
      </div>
    </li>
  )
}

/** Another record: a search of the provider, or a TMDB id or address pasted as is. */
function Searcher({ entry, busy, onChoose }: { entry: ReviewEntry; busy: string | null; onChoose: (c: Found, label: string) => void }) {
  const it = entry.item
  const [q, setQ] = useState('')
  const [found, setFound] = useState<{ q: string; items: Found[] } | null>(null)
  const [searching, setSearching] = useState(false)
  const [error, setError] = useState('')
  const pasted = tmdbId(q)
  const ti = t.manage.identify

  const search = async () => {
    const query = q.trim()
    if (!query) return
    if (pasted) return onChoose({ provider: 'tmdb', external_id: pasted, title: `TMDB ${pasted}`, year: null, score: 1 }, `TMDB ${pasted}`)
    setSearching(true)
    setError('')
    try {
      const kind = it.kind === 'series' ? 'series' : 'movie'
      // i18n-ignore: API path
      const res = await api<{ items: Found[] }>(`/api/v1/admin/metadata/search?q=${encodeURIComponent(query)}&kind=${kind}`)
      setFound({ q: query, items: res.items ?? [] })
    } catch (e) {
      setError(errorText(e, 'catalog'))
    } finally {
      setSearching(false)
    }
  }

  return (
    <div className={styles.searcher}>
      <form
        className={styles.other}
        onSubmit={(e) => {
          e.preventDefault()
          void search()
        }}
      >
        <TextInput value={q} onChange={(e) => setQ(e.target.value)} placeholder={ti.searchPlaceholder} aria-label={ti.searchFor(it.title)} />
        <Button type="submit" variant="secondary" size="sm" icon={<Search size={14} aria-hidden="true" />} disabled={!q.trim() || !!busy} busy={searching || (!!pasted && busy === pasted)}>
          {pasted ? ti.matchTmdb(pasted) : ti.search}
        </Button>
      </form>
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
      {found && (
        <div className={styles.found} aria-live="polite">
          {found.items.length === 0 ? (
            <p className={styles.keepHint}>{ti.notFound(found.q)}</p>
          ) : (
            <ul className={styles.candidates}>
              {found.items.map((c) => (
                <Candidate key={`${c.provider}:${c.external_id}`} c={c} busy={busy} onChoose={() => onChoose(c, `${c.title}${c.year ? ` (${c.year})` : ''}`)} />
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}

function Candidate({ c, busy, onChoose }: { c: Found; busy: string | null; onChoose: () => void }) {
  const pct = Math.round(c.score * 100)
  return (
    <li className={styles.candidate}>
      <span className={styles.candPoster} aria-hidden="true">
        {c.poster_url ? <img src={sized(c.poster_url, 360)} alt="" loading="lazy" decoding="async" /> : <ImageOff size={16} />}
      </span>
      <span className={styles.candText}>
        <span className={styles.candTitle}>
          <b>{c.title}</b>
          {c.year ? <span className={styles.year}>{c.year}</span> : null}
        </span>
        {c.original_title && c.original_title !== c.title && <span className={styles.candOriginal}>{c.original_title}</span>}
        {c.overview && <span className={styles.candOverview}>{c.overview}</span>}
      </span>
      <span className={styles.score} aria-label={t.manage.identify.confidence(pct)}>
        <span className={styles.scoreBar} aria-hidden="true">
          <span style={{ transform: `scaleX(${c.score})` }} />
        </span>
        <span className="tabular">{t.manage.percent(pct)}</span>
      </span>
      <Button variant="contrast" size="sm" disabled={!!busy} busy={busy === c.external_id} onClick={onChoose}>
        {t.manage.identify.choose}
      </Button>
    </li>
  )
}
