import { RefreshCw, Search, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import { Shelf } from '../../../components/Shelf'
import { Button } from '../../../design/primitives/Button'
import { useResource, useResourceIf } from '../../../api/store'
import { refreshHome, ytHomeResource, ytSearchResource } from '../../../lib/ytmusic'
import { useMe } from '../../../lib/serverSession'
import type { YtShelf } from '../../../lib/ytmusic'
import { t } from '../../../i18n'
import base from '../Music.module.css'
import { OwnAccount } from './OwnAccount'
import { TrackRow, YtCard } from './parts'
import styles from './YouTube.module.css'

/** A row of the page, drawn for what it holds. */
export function YtShelfView({ s, lead }: { s: YtShelf; lead?: boolean }) {
  const tracks = s.items.every((i) => i.kind === 'track')
  const artists = s.items.every((i) => i.kind === 'artist')
  if (tracks && lead) {
    // The first row: songs in columns of four, as quick picks.
    return (
      <section className={styles.lead} aria-labelledby={`yt-${s.id}`}>
        <header className={styles.leadHead}>
          <h2 id={`yt-${s.id}`} className={base.h2}>
            {s.title}
          </h2>
          {s.why && <p className={styles.why}>{s.why}</p>}
        </header>
        <ul className={styles.picks}>
          {s.items.map((it, i) => (
            <TrackRow key={it.id} it={it} list={s.items} order={i} />
          ))}
        </ul>
      </section>
    )
  }
  return (
    <div className={styles.shelf}>
      {s.why && <p className={`${base.kicker} ${styles.whyAbove}`}>{s.why}</p>}
      <Shelf title={s.title} columns={artists ? 8 : 6} minItemWidth={artists ? 130 : 160}>
        {s.items.map((it, i) => (
          <YtCard key={`${it.kind}-${it.id}`} it={it} list={s.items} order={Math.min(i, 12)} />
        ))}
      </Shelf>
    </div>
  )
}

/** What YouTube Music finds for q: also under the library's results in the music search. */
export function YtResults({ q }: { q: string }) {
  const r = useResource(ytSearchResource, q)
  const ty = t.catalog.music.youtube
  if (r.status === 'error') return <p className={styles.note}>{ty.failed}</p>
  if (!r.data)
    return (
      <p className={styles.note} aria-live="polite">
        {ty.searching}
      </p>
    )
  if (r.data.length === 0) return <p className={styles.note}>{ty.noResult(q)}</p>
  return (
    <div className={base.sections}>
      {r.data.map((s) =>
        s.id === 'songs' ? (
          <section key={s.id} aria-labelledby="yt-songs">
            <h2 id="yt-songs" className={base.h2}>
              {s.title}
            </h2>
            <ul className={styles.list}>
              {s.items.slice(0, 8).map((it, i) => (
                <TrackRow key={it.id} it={it} list={s.items} order={i} />
              ))}
            </ul>
          </section>
        ) : (
          <YtShelfView key={s.id} s={s} />
        ),
      )}
    </div>
  )
}

function Home() {
  const h = useResourceIf(true, ytHomeResource)
  const [refreshing, setRefreshing] = useState(false)
  // The module's own YouTube account serves its administrator only; each
  // account may link its own (ADR 0059).
  const admin = useMe()?.role === 'admin'
  const ty = t.catalog.music.youtube
  if (h.status === 'error' && !h.data) {
    return (
      <div className={styles.note}>
        <p>{ty.failed}</p>
        <Button variant="secondary" onClick={() => void refreshHome()}>
          {ty.retry}
        </Button>
      </div>
    )
  }
  if (!h.data) {
    return (
      <div className={styles.waiting} aria-busy="true">
        <p className={styles.note}>{ty.loading}</p>
        <div className={styles.ghosts} aria-hidden="true">
          {Array.from({ length: 8 }, (_, i) => (
            <span key={i} className={styles.ghost} style={{ '--i': i } as CSSProperties} />
          ))}
        </div>
      </div>
    )
  }
  return (
    <>
      <div className={styles.introRow}>
        <p className={styles.intro}>{h.data.account ? ty.intro : ty.guest}</p>
        {h.data.account && (
          <Button
            variant="secondary"
            size="sm"
            icon={<RefreshCw size={15} className={refreshing ? styles.spin : undefined} />}
            disabled={refreshing}
            onClick={() => {
              setRefreshing(true)
              void refreshHome().finally(() => setRefreshing(false))
            }}
          >
            {ty.refresh}
          </Button>
        )}
        <OwnAccount admin={admin} account={h.data.account} />
      </div>
      <div className={base.sections}>
        {h.data.shelves.map((s, i) => (
          <YtShelfView key={s.id} s={s} lead={i === 0} />
        ))}
      </div>
    </>
  )
}

/** The YouTube Music tab of the music page: a search, and the suggestions. */
export function YouTubeView() {
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const ty = t.catalog.music.youtube
  // Searched when the typing rests.
  useEffect(() => {
    const id = window.setTimeout(() => setQ(text.trim()), 450)
    return () => window.clearTimeout(id)
  }, [text])
  return (
    <div className={styles.view}>
      <form
        className={styles.search}
        role="search"
        onSubmit={(e) => {
          e.preventDefault()
          setQ(text.trim())
        }}
      >
        <Search size={18} aria-hidden="true" className={styles.searchIcon} />
        <input
          className={styles.searchInput}
          type="search"
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={ty.searchHint}
          aria-label={ty.searchLabel}
          maxLength={200}
        />
        {text && (
          <button
            type="button"
            className={styles.searchClear}
            aria-label={ty.clear}
            onClick={() => {
              setText('')
              setQ('')
            }}
          >
            <X size={16} aria-hidden="true" />
          </button>
        )}
      </form>
      {q ? <YtResults q={q} /> : <Home />}
    </div>
  )
}
