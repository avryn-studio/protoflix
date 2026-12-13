import { useEffect, useRef, useState } from 'react'
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp, Search } from 'lucide-react'
import { useSearchParams } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { formatBytes, formatNumber, formatRelative, t } from '../../i18n'
import { searchDownloads, type SearchResult } from '../../lib/downloads'
import { choose, merge, noFilters, type Filters, type Found, type Sort } from './search'
import { words } from './words'
import styles from './SearchPanel.module.css'
import page from './Downloads.module.css'

const PER_PAGE = 20
/** The columns, and the order a click on each gives; reliability follows the seeders. */
const HEADS: ['health' | 'seeders' | 'leechers' | 'size' | 'age', Sort | null][] = [
  ['health', null],
  ['seeders', 'seeders'],
  ['leechers', 'leechers'],
  ['size', 'largest'],
  ['age', 'recent'],
]

type Answer = { query: string; list: Found[]; next: number; more: boolean; failed: string[] }

/*
 * Search through the indexers the administrator added (ADR 0024). A result only fills
 * the form: nothing is added until the person says so, with its destination.
 */
export function SearchPanel({ onPick }: { onPick: (r: SearchResult) => void }) {
  const tx = words()
  // Come from a saga's missing work (?q=title year): searched at once.
  const [params] = useSearchParams()
  const asked = params.get('q')?.slice(0, 200) ?? ''
  const [query, setQuery] = useState(asked)
  const [answer, setAnswer] = useState<Answer | null>(null)
  const [filters, setFilters] = useState<Filters>(noFilters)
  const [at, setAt] = useState(0)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const head = useRef<HTMLDivElement>(null)

  const run = async (text: string) => {
    if (!text || busy) return
    setBusy(true)
    setError('')
    try {
      const a = await searchDownloads(text)
      setAnswer({ query: text, list: merge([], a.results), next: 1, more: !!a.more, failed: a.failed ?? [] })
      setFilters((f) => ({ ...noFilters, sort: f.sort }))
      setAt(0)
    } catch (err) {
      setAnswer(null)
      setError(errorText(err, 'downloads'))
    } finally {
      setBusy(false)
    }
  }

  const shown = answer ? choose(answer.list, filters) : []
  const pages = Math.max(1, Math.ceil(shown.length / PER_PAGE))
  const here = Math.min(at, pages - 1)

  const go = async (to: number) => {
    if (busy || !answer) return
    // Past what is loaded: the indexers' next page. It may add nothing to these filters.
    if (to >= pages) {
      setBusy(true)
      setError('')
      try {
        const a = await searchDownloads(answer.query, answer.next)
        const list = merge(answer.list, a.results)
        setAnswer({ ...answer, list, next: answer.next + 1, more: !!a.more && list.length > answer.list.length, failed: a.failed ?? [] })
        to = Math.min(to, Math.max(0, Math.ceil(choose(list, filters).length / PER_PAGE) - 1))
      } catch (err) {
        setError(errorText(err, 'downloads'))
        return
      } finally {
        setBusy(false)
      }
    }
    setAt(to)
    head.current?.scrollIntoView({ block: 'nearest' })
  }
  const filter = (f: Partial<Filters>) => {
    setFilters({ ...filters, ...f })
    setAt(0)
  }

  const ran = useRef(false)
  useEffect(() => {
    if (ran.current || !asked.trim()) return
    ran.current = true
    void run(asked.trim())
    // Once, for the query the address brought.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asked])

  // Only the choices that part these results.
  const present = (read: (r: Found) => string | undefined, all: string[]) => {
    const seen = new Set(answer?.list.map(read))
    const some = all.filter((v) => seen.has(v))
    return seen.size > 1 ? some : []
  }
  const groups = [
    { key: 'kind' as const, label: tx.kind, names: tx.kinds as Record<string, string>, values: present((r) => r.kind, ['movie', 'series', 'music', 'other']) },
    { key: 'quality' as const, label: tx.quality, names: tx.qualities as Record<string, string>, values: present((r) => r.facts.quality, ['2160p', '1080p', '720p', 'sd']) },
    { key: 'language' as const, label: tx.language, names: tx.languages as Record<string, string>, values: present((r) => r.facts.language, ['fr', 'vost']) },
  ].filter((g) => g.values.length)

  return (
    <section className={styles.search} aria-label={tx.title}>
      <form
        className={styles.form}
        onSubmit={(e) => {
          e.preventDefault()
          void run(query.trim())
        }}
      >
        <label className={`${page.inputWrap} ${styles.field}`}>
          <Search className={page.inputIcon} size={18} aria-hidden="true" />
          <input className={page.input} value={query} maxLength={200} placeholder={tx.placeholder} aria-label={tx.title} onChange={(e) => setQuery(e.target.value)} />
        </label>
        <button className={styles.submit} disabled={busy || !query.trim()}>
          {busy ? tx.searching : tx.submit}
        </button>
      </form>
      {error && (
        <p className={page.warn} role="alert">
          {error}
        </p>
      )}
      {!!answer?.failed.length && <p className={page.hintLine}>{tx.failed(answer.failed.join(', '))}</p>}
      {answer && !answer.list.length && <p className={page.hintLine}>{tx.none}</p>}
      {answer && answer.list.length > 0 && (
        <>
          <div className={styles.bar} ref={head}>
            {groups.map((g) => (
              <div key={g.key} className={styles.chips} role="group" aria-label={g.label}>
                {g.values.map((v) => (
                  <button key={v} type="button" className={styles.chip} aria-pressed={filters[g.key] === v} onClick={() => filter({ [g.key]: filters[g.key] === v ? '' : v })}>
                    {g.names[v]}
                  </button>
                ))}
              </div>
            ))}
            <label className={styles.sort}>
              <span>{tx.sort}</span>
              <select value={filters.sort} onChange={(e) => filter({ sort: e.target.value as Sort })}>
                {(Object.keys(tx.sorts) as Sort[]).map((s) => (
                  <option key={s} value={s}>
                    {tx.sorts[s]}
                  </option>
                ))}
              </select>
            </label>
          </div>

          {shown.length === 0 && <p className={page.hintLine}>{tx.noneHere}</p>}
          {shown.length > 0 && (
            <div className={styles.heads}>
              {HEADS.map(([col, sort]) =>
                sort ? (
                  <button key={col} type="button" aria-pressed={filters.sort === sort || (col === 'size' && filters.sort === 'smallest')} onClick={() => filter({ sort: col === 'size' && filters.sort === 'largest' ? 'smallest' : sort })}>
                    {tx.cols[col]}
                    {(filters.sort === sort || (col === 'size' && filters.sort === 'smallest')) && (filters.sort === 'smallest' ? <ChevronUp size={13} aria-hidden="true" /> : <ChevronDown size={13} aria-hidden="true" />)}
                  </button>
                ) : (
                  <span key={col}>{tx.cols[col]}</span>
                ),
              )}
            </div>
          )}
          <ul className={styles.results} aria-busy={busy}>
            {shown.slice(here * PER_PAGE, (here + 1) * PER_PAGE).map((r) => (
              <Result key={r.key} r={r} onPick={() => onPick(r)} />
            ))}
          </ul>

          <nav className={styles.pager} aria-label={tx.pages}>
            <span className={styles.count} aria-live="polite">
              {shown.length > 0 && tx.range(here * PER_PAGE + 1, Math.min((here + 1) * PER_PAGE, shown.length), shown.length, answer.more)}
            </span>
            <button type="button" className={page.icon} onClick={() => void go(here - 1)} disabled={busy || here === 0} aria-label={t.downloads.page.prev}>
              <ChevronLeft size={16} />
            </button>
            <button type="button" className={page.icon} onClick={() => void go(here + 1)} disabled={busy || (here >= pages - 1 && !answer.more)} aria-label={t.downloads.page.next}>
              <ChevronRight size={16} />
            </button>
          </nav>
        </>
      )}
    </section>
  )
}

/* Four bars, as a phone shows its signal; the word beside says the same. */
const BARS = { unknown: 0, dead: 0, weak: 1, fair: 3, good: 4 }

function Result({ r, onPick }: { r: Found; onPick: () => void }) {
  const tx = words()
  // A server before 1.4.0 does not say.
  const health = r.health ?? 'unknown'
  const { name, years, set, tags } = r.facts
  const known = health !== 'unknown'
  return (
    <li className={styles.result}>
      <div className={styles.body}>
        <span className={styles.title}>
          <b>{name}</b>
          {years && <span className="tabular">{years}</span>}
          {set && <em>{tx.set}</em>}
          <span className={styles.tags}>
            {tags.map((x) => (
              <i key={x}>{x}</i>
            ))}
          </span>
        </span>
        <span className={styles.release} title={r.title}>
          {[r.source, r.grabs ? tx.grabs(r.grabs) : '', r.title].filter(Boolean).join(' · ')}
        </span>
      </div>
      <dl className={styles.figures} data-health={health}>
        <div className={styles.health}>
          <dt>{tx.cols.health}</dt>
          <dd>
            <span className={styles.bars} aria-hidden="true">
              {[1, 2, 3, 4].map((n) => (
                <i key={n} data-on={n <= BARS[health] || undefined} />
              ))}
            </span>
            {tx.health[health]}
          </dd>
        </div>
        <div className={styles.seeders}>
          <dt>{tx.cols.seeders}</dt>
          <dd>{known ? formatNumber(r.seeders) : '—'}</dd>
        </div>
        <div>
          <dt>{tx.cols.leechers}</dt>
          <dd>{r.leechers === undefined ? '—' : formatNumber(r.leechers)}</dd>
        </div>
        <div>
          <dt>{tx.cols.size}</dt>
          <dd>{r.size > 0 ? formatBytes(r.size) : '—'}</dd>
        </div>
        <div className={styles.age}>
          <dt>{tx.cols.age}</dt>
          <dd>{r.published ? formatRelative(r.published) : '—'}</dd>
        </div>
      </dl>
      <button type="button" className={styles.pick} onClick={onPick} aria-label={tx.pickThis(r.title)}>
        {tx.pick}
      </button>
    </li>
  )
}
