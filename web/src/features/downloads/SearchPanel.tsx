import { useEffect, useRef, useState } from 'react'
import { Search } from 'lucide-react'
import { useSearchParams } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { formatBytes, t } from '../../i18n'
import { searchDownloads, type SearchAnswer } from '../../lib/downloads'
import styles from './Downloads.module.css'

/*
 * Search through the indexers the administrator added (ADR 0024). A result only fills
 * the form: nothing is added until the person says so, with its destination.
 */
export function SearchPanel({ onPick }: { onPick: (magnet: string) => void }) {
  const tx = t.downloads.search
  // Come from a saga's missing work (?q=title year): searched at once.
  const [params] = useSearchParams()
  const asked = params.get('q')?.slice(0, 200) ?? ''
  const [query, setQuery] = useState(asked)
  const [answer, setAnswer] = useState<SearchAnswer | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const run = async (text: string) => {
    if (!text || busy) return
    setBusy(true)
    setError('')
    try {
      setAnswer(await searchDownloads(text))
    } catch (err) {
      setAnswer(null)
      setError(errorText(err, 'downloads'))
    } finally {
      setBusy(false)
    }
  }
  const search = (e: React.FormEvent) => {
    e.preventDefault()
    void run(query.trim())
  }
  const ran = useRef(false)
  useEffect(() => {
    if (ran.current || !asked.trim()) return
    ran.current = true
    void run(asked.trim())
    // Once, for the query the address brought.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asked])

  return (
    <section className={styles.search} aria-label={tx.title}>
      <form className={styles.searchForm} onSubmit={search}>
        <label className={styles.inputWrap}>
          <Search className={styles.inputIcon} size={18} aria-hidden="true" />
          <input className={styles.input} value={query} maxLength={200} placeholder={tx.placeholder} aria-label={tx.title} onChange={(e) => setQuery(e.target.value)} />
        </label>
        <button className={styles.searchButton} disabled={busy || !query.trim()}>
          {busy ? tx.searching : tx.submit}
        </button>
      </form>
      {error && (
        <p className={styles.warn} role="alert">
          {error}
        </p>
      )}
      {answer && answer.failed && answer.failed.length > 0 && <p className={styles.hintLine}>{tx.failed(answer.failed.join(', '))}</p>}
      {answer && answer.results.length === 0 && <p className={styles.hintLine}>{tx.none}</p>}
      {answer && answer.results.length > 0 && (
        <ul className={styles.searchResults}>
          {answer.results.map((r) => (
            <li key={r.magnet} className={styles.searchResult}>
              <span className={styles.searchTitle}>{r.title}</span>
              <span className={styles.searchMeta}>
                {r.size > 0 ? `${formatBytes(r.size)} · ` : ''}
                {tx.seeders(r.seeders)} · {r.source}
              </span>
              <button type="button" className={styles.searchButton} onClick={() => onPick(r.magnet)}>
                {tx.pick}
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
