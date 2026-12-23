import { Hand, Search, SearchX, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { myRequestsResource, requestSearchResource, requestsApi } from '../../api/resources/requests'
import type { RequestTitle, TitleRequest } from '../../api/resources/requests'
import { invalidate, useResource, useResourceIf } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { EmptyState } from '../../design/primitives/EmptyState'
import { IconButton } from '../../design/primitives/IconButton'
import { Skeleton } from '../../design/primitives/Skeleton'
import { toast } from '../../design/primitives/toast'
import { formatRelative } from '../../i18n'
import { ApiError } from '../../lib/api'
import { useActiveModules } from '../../lib/catalog'
import { titlePath } from '../../lib/routes'
import me from '../me/Me.module.css'
import { PageHead } from '../me/parts'
import { AskDialog } from './AskDialog'
import styles from './Requests.module.css'
import { Poster, StateChip } from './parts'
import { requestError, whatOf, words } from './words'

/*
 * « Demandes » (ADR 0071): look for a title the server does not have, ask for
 * it, and follow what became of it. The search is in the address (?q=): the
 * catalogue's own search leads here with the words already typed.
 */
export function RequestsPage() {
  const w = words()
  const active = useActiveModules()
  const [params, setParams] = useSearchParams()
  const q = (params.get('q') ?? '').trim().slice(0, 200)
  const [text, setText] = useState(q)
  const [asking, setAsking] = useState<RequestTitle | null>(null)
  const mine = useResource(myRequestsResource)

  // The address follows the field, once typing stops: each search asks the source of films and series.
  useEffect(() => {
    const next = text.trim()
    if (next === q) return
    const timer = window.setTimeout(() => setParams(next ? { q: next } : {}, { replace: true }), 450)
    return () => window.clearTimeout(timer)
  }, [text, q, setParams])
  const [seenQ, setSeenQ] = useState(q)
  if (seenQ !== q) {
    setSeenQ(q)
    if (text.trim() !== q) setText(q)
  }

  // i18n-ignore: module id and error code
  const off = !active.has('requests') && mine.error instanceof ApiError && mine.error.code === 'module_disabled'
  if (off) {
    return (
      <div className={me.page}>
        <EmptyState icon={Hand} title={w.off} text={w.offText} />
      </div>
    )
  }
  return (
    <div className={me.page}>
      <PageHead title={w.title} sub={w.sub} />
      <label className={styles.field}>
        <Search size={20} aria-hidden="true" className={styles.fieldIcon} />
        <span className={styles.srOnly}>{w.search}</span>
        <input type="search" className={styles.input} value={text} onChange={(e) => setText(e.target.value)} placeholder={w.placeholder} enterKeyHint="search" maxLength={200} />
      </label>
      {q && <Results q={q} onAsk={setAsking} />}
      <Mine />
      {asking && <AskDialog title={asking} onClose={() => setAsking(null)} />}
    </div>
  )
}

function Results({ q, onAsk }: { q: string; onAsk: (r: RequestTitle) => void }) {
  const w = words()
  const snap = useResourceIf(true, requestSearchResource, q)
  const list = snap.data
  return (
    <section className={styles.block} aria-labelledby="request-results" aria-busy={!list && snap.status !== 'error'}>
      <h2 id="request-results" className={styles.heading}>
        {w.results}
      </h2>
      {!list && snap.status === 'error' ? (
        <EmptyState
          icon={SearchX}
          title={w.failed}
          text={requestError(snap.error)}
          action={
            <Button variant="secondary" size="md" onClick={() => invalidate(requestSearchResource)}>
              {w.retry}
            </Button>
          }
        />
      ) : !list ? (
        <div className={styles.results}>
          <Skeleton shape="card" width="100%" count={3} />
        </div>
      ) : list.length === 0 ? (
        <EmptyState icon={SearchX} title={w.none(q)} text={w.noneHint} />
      ) : (
        <ul className={styles.results}>
          {list.map((r, i) => (
            <Result key={r.id} r={r} order={Math.min(i, 12)} onAsk={() => onAsk(r)} />
          ))}
        </ul>
      )}
    </section>
  )
}

function Result({ r, order, onAsk }: { r: RequestTitle; order: number; onAsk: () => void }) {
  const w = words()
  // A film is asked for once; a series, season by season.
  const done = r.kind === 'movie' ? r.asked.find((a) => a.state !== 'refused') : r.asked.find((a) => a.season === null && a.state !== 'refused')
  const some = r.asked.length > 0
  return (
    <li className={styles.result} style={{ '--i': order } as CSSProperties}>
      <Poster title={r.title} url={r.poster_url} />
      <div className={styles.what}>
        <b className={styles.name}>{r.title}</b>
        <span className={styles.meta}>{[r.year ?? '', w.kinds[r.kind]].filter(Boolean).join(' · ')}</span>
        {r.overview && <p className={styles.overview}>{r.overview}</p>}
        <div className={styles.actions}>
          {r.item_id && (
            <Link to={titlePath(r.item_id)} viewTransition className={buttonClass('secondary', 'sm')} aria-label={`${w.open}, ${r.title}`}>
              {w.open}
            </Link>
          )}
          {r.kind === 'movie' && r.item_id ? (
            <span className={styles.meta}>{w.here}</span>
          ) : done ? (
            <StateChip state={done.state} />
          ) : (
            <Button variant={r.item_id || some ? 'secondary' : 'contrast'} size="sm" onClick={onAsk} aria-label={r.item_id ? `${w.askSeason}, ${r.title}` : w.askThis(r.title)}>
              {r.item_id ? w.askSeason : some && r.kind === 'series' ? w.askMore : w.ask}
            </Button>
          )}
        </div>
      </div>
    </li>
  )
}

function Mine() {
  const w = words()
  const snap = useResource(myRequestsResource)
  const list = snap.data?.items ?? []
  const max = snap.data?.waiting_max
  return (
    <section className={styles.block} aria-labelledby="my-requests">
      <header className={styles.headRow}>
        <h2 id="my-requests" className={styles.heading}>
          {w.mine}
        </h2>
        {snap.data && max !== null && max !== undefined && snap.data.waiting > 0 && <span className={styles.meta}>{w.waiting(snap.data.waiting, max)}</span>}
      </header>
      {!snap.data && snap.status === 'error' ? (
        <EmptyState icon={Hand} title={requestError(snap.error)} />
      ) : !snap.data ? (
        <div className={styles.list} aria-busy="true">
          <Skeleton shape="card" width="100%" count={2} />
        </div>
      ) : list.length === 0 ? (
        <EmptyState icon={Hand} title={w.mineEmpty} text={w.mineEmptyText} />
      ) : (
        <ul className={styles.list}>
          {list.map((r, i) => (
            <MyRequest key={r.id} r={r} order={Math.min(i, 12)} />
          ))}
        </ul>
      )}
    </section>
  )
}

function MyRequest({ r, order }: { r: TitleRequest; order: number }) {
  const w = words()
  const [busy, setBusy] = useState(false)
  const open = r.state === 'pending' || r.state === 'accepted'
  const what = whatOf(r)
  const remove = async () => {
    if (busy) return
    setBusy(true)
    try {
      await requestsApi.withdraw(r.id)
      invalidate(myRequestsResource)
      invalidate(requestSearchResource)
      toast(open ? w.withdrawn(what) : w.forgotten(what))
    } catch (e) {
      toast(requestError(e))
      setBusy(false)
    }
  }
  const when = r.arrived_at ? w.arrived(formatRelative(r.arrived_at)) : r.decided_at ? w.answered(formatRelative(r.decided_at)) : w.asked(formatRelative(r.asked_at))
  return (
    <li className={styles.entry} style={{ '--i': order } as CSSProperties} data-state={r.state}>
      <Poster title={r.title} url={r.poster_url} />
      <div className={styles.what}>
        <b className={styles.name}>{r.title}</b>
        <span className={styles.meta}>
          {[r.year ?? '', r.season !== null ? w.season(r.season) : r.kind === 'series' ? w.wholeSeries : w.kinds.movie].filter(Boolean).join(' · ')}
        </span>
        <span className={styles.status}>
          <StateChip state={r.state} />
          <span className={styles.meta}>{when}</span>
        </span>
        {r.reason && (
          <p className={styles.quote}>
            <span>{w.reason}</span>
            {r.reason}
          </p>
        )}
        {r.note && (
          <p className={styles.quote}>
            <span>{w.yourNote}</span>
            {r.note}
          </p>
        )}
        {r.item_id && (
          <div className={styles.actions}>
            <Link to={titlePath(r.item_id)} viewTransition className={buttonClass('contrast', 'sm')} aria-label={`${w.open}, ${r.title}`}>
              {w.open}
            </Link>
          </div>
        )}
      </div>
      <IconButton size="sm" label={open ? w.withdrawThis(what) : w.forget(what)} tooltip="none" /* i18n-ignore: no tooltip */ className={styles.remove} disabled={busy} onClick={() => void remove()}>
        <X size={15} aria-hidden="true" />
      </IconButton>
    </li>
  )
}
