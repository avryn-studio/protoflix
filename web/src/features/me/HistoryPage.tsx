import { Check, History, MonitorSmartphone, Play, RotateCcw, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { IconButton } from '../../design/primitives/IconButton'
import { history } from '../../data/history'
import type { HistoryEntry } from '../../data/history'
import { getTitle } from '../../data/titles'
import { playerPath, titlePath } from '../../lib/routes'
import { toTitleDetail, useOnServer } from '../../lib/library'
import { continueResource, historyPage, historyResource } from '../../api/resources/me'
import type { ApiHistoryEntry } from '../../api/resources/me'
import { errorText } from '../../api/errors'
import { at, mutate, put, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Skeleton } from '../../design/primitives/Skeleton'
import { toast } from '../../design/primitives/toast'
import { api, ApiError } from '../../lib/api'
import { formatDate, formatTime, t } from '../../i18n'
import styles from './Me.module.css'
import { Art, PageHead } from './parts'

const days = ['today', 'yesterday', 'week', 'earlier'] as const

function Row({ h, order, onRemove }: { h: HistoryEntry; order: number; onRemove: () => void }) {
  const title = getTitle(h.id)!
  const th = t.account.history
  const ep = h.season && title.seasons?.find((s) => s.n === h.season)?.episodes.find((e) => e.n === h.episode)
  const done = h.progress >= 1
  const play = playerPath(title.id, h.season, h.episode)
  return (
    <li className={styles.row} style={{ '--i': order, '--tint': title.tint } as CSSProperties}>
      <span className={styles.dot} aria-hidden="true" />
      <Link to={play} className={styles.rowThumb} aria-label={done ? th.rewatchTitle(title.title) : th.resumeTitle(title.title)}>
        <span className={styles.rowZoom} style={{ '--fx': `${Math.round((ep ? ep.focusX : 0.5) * 100)}%` } as CSSProperties} data-ep={ep ? '' : undefined}>
          <Art t={title} sizes="200px" focusX={ep ? ep.focusX : undefined} className={styles.fill} />
        </span>
        <span className={styles.rowPlay} aria-hidden="true">
          {done ? <RotateCcw size={16} /> : <Play size={16} fill="currentColor" strokeWidth={0} />}
        </span>
        {!done && (
          <span className={styles.rowBar}>
            <span style={{ transform: `scaleX(${h.progress})` }} />
          </span>
        )}
      </Link>
      <div className={styles.rowMain}>
        <Link to={titlePath(title.id)} viewTransition className={styles.rowTitle}>
          {title.title}
        </Link>
        {ep && (
          <span className={styles.rowEp}>
            {th.episode(h.season!, h.episode!, ep.title)}
          </span>
        )}
        <span className={styles.rowMeta}>
          {done ? (
            <span className={styles.finished}>
              <Check size={12} strokeWidth={3} aria-hidden="true" /> {t.common.done}
            </span>
          ) : (
            <span>{th.seen(Math.round(h.progress * 100))}</span>
          )}
          <span className={styles.sep} aria-hidden="true" />
          {h.at}
          <span className={styles.sep} aria-hidden="true" />
          <MonitorSmartphone size={13} aria-hidden="true" />
          {h.device}
        </span>
      </div>
      <div className={styles.rowActions}>
        <Link to={play} className={styles.pill}>
          {done ? <RotateCcw size={14} aria-hidden="true" /> : <Play size={14} fill="currentColor" strokeWidth={0} aria-hidden="true" />}
          {done ? th.rewatch : th.resume}
        </Link>
        <IconButton size="sm" tooltip="top" /* i18n-ignore: tooltip position */ label={th.remove} onClick={onRemove}>
          <X size={15} aria-hidden="true" />
        </IconButton>
      </div>
    </li>
  )
}

/* ---------- On a server: what it recorded for this account (/me/history) ---------- */

type Day = (typeof days)[number]

function dayOf(iso: string, now = new Date()): Day {
  const at = new Date(iso).getTime()
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  if (at >= start) return 'today'
  if (at >= start - 86_400_000) return 'yesterday'
  if (at >= start - 6 * 86_400_000) return 'week'
  return 'earlier'
}

const when = (iso: string, day: Day) => (day === 'today' || day === 'yesterday' ? t.account.history.at(formatTime(iso)) : formatDate(iso, { weekday: 'long', day: 'numeric', month: 'long' }))

function ServerRow({ h, order, onRemove }: { h: ApiHistoryEntry; order: number; onRemove: () => void }) {
  const it = h.item
  const title = toTitleDetail(it)
  const th = t.account.history
  const episode = it.kind === 'episode'
  // An episode opens in its series when the server names it (parent_id); alone otherwise.
  const inSeries = episode && !!h.parent_id && !!h.season_number && !!it.index_number
  const play = inSeries ? playerPath(h.parent_id!, h.season_number, it.index_number) : playerPath(it.id)
  const page = titlePath(h.parent_id ?? it.id)
  const name = episode ? (h.parent_title ?? it.title) : it.title
  const day = dayOf(h.watched_at)
  return (
    <li className={styles.row} style={{ '--i': order, '--tint': title.tint } as CSSProperties}>
      <span className={styles.dot} aria-hidden="true" />
      <Link to={play} className={styles.rowThumb} aria-label={th.rewatchTitle(name)}>
        <span className={styles.rowZoom}>
          <Art t={title} sizes="200px" className={styles.fill} />
        </span>
        <span className={styles.rowPlay} aria-hidden="true">
          <RotateCcw size={16} />
        </span>
      </Link>
      <div className={styles.rowMain}>
        <Link to={page} viewTransition className={styles.rowTitle}>
          {name}
        </Link>
        {episode && !!h.season_number && !!it.index_number && (
          <span className={styles.rowEp}>
            {th.episode(h.season_number, it.index_number, it.title)}
          </span>
        )}
        <span className={styles.rowMeta}>
          <span className={styles.finished}>
            <Check size={12} strokeWidth={3} aria-hidden="true" /> {th.watched}
          </span>
          <span className={styles.sep} aria-hidden="true" />
          {when(h.watched_at, day)}
          {title.extent && !episode && (
            <>
              <span className={styles.sep} aria-hidden="true" />
              {title.extent}
            </>
          )}
        </span>
      </div>
      <div className={styles.rowActions}>
        <Link to={play} className={styles.pill}>
          <RotateCcw size={14} aria-hidden="true" />
          {th.rewatch}
        </Link>
        {/* This viewing goes, and the server also clears that work's position and « vu » mark: it leaves « Reprendre ». */}
        <IconButton size="sm" tooltip="top" /* i18n-ignore: tooltip position */ label={th.removeTitle(episode && !!h.season_number && !!it.index_number ? `${name}, ${th.episode(h.season_number, it.index_number, it.title)}` : name)} onClick={onRemove}>
          <X size={15} aria-hidden="true" />
        </IconButton>
      </div>
    </li>
  )
}

function ServerHistory() {
  const snap = useResource(historyResource)
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState<'more' | 'clear' | null>(null)
  const [error, setError] = useState('')
  const page = snap.data
  const rows = page?.items ?? []

  const more = async () => {
    if (!page?.next_cursor) return
    setBusy('more')
    setError('')
    try {
      const next = await historyPage(page.next_cursor)
      put(historyResource, [], { items: [...page.items, ...next.items], next_cursor: next.next_cursor })
    } catch (e) {
      setError(errorText(e, 'general'))
    } finally {
      setBusy(null)
    }
  }

  /** One viewing out of the history; one already gone (404) is gone all the same. */
  const remove = async (id: string) => {
    setError('')
    try {
      await mutate(
        () =>
          api<void>(`/api/v1/me/history/${encodeURIComponent(id)}`, { method: 'DELETE' }).catch((e) => {
            if (!(e instanceof ApiError && e.status === 404)) throw e
          }),
        { optimistic: [{ target: at(historyResource), update: (p) => { const page = p as { items: ApiHistoryEntry[]; next_cursor: string | null }; return { ...page, items: page.items.filter((x) => x.id !== id) } } }], invalidate: [at(continueResource)] },
      )
    } catch (e) {
      setError(errorText(e, 'general'))
    }
  }

  const clear = async () => {
    setBusy('clear')
    setError('')
    try {
      await mutate(() => api<void>('/api/v1/me/history', { method: 'DELETE' }), {
        optimistic: [{ target: at(historyResource), update: () => ({ items: [], next_cursor: null }) }],
        // The server cleared those works' positions too: « Reprendre » is read again.
        invalidate: [at(continueResource)],
      })
      setConfirm(false)
      toast(t.account.history.cleared)
    } catch (e) {
      setError(errorText(e, 'general'))
    } finally {
      setBusy(null)
    }
  }

  if (!page && snap.status !== 'error') {
    return (
      <div className={styles.page} aria-busy="true">
        <PageHead title={t.account.history.title} sub={' '} />
        <div className={styles.timeline}>
          <Skeleton shape="line" width="30%" count={1} />
        </div>
      </div>
    )
  }

  const th = t.account.history
  return (
    <div className={styles.page}>
      <PageHead
        title={th.title}
        sub={rows.length ? th.count(rows.length, !!page?.next_cursor) : th.none}
      >
        {rows.length > 0 &&
          (confirm ? (
            <div className={styles.confirm} role="group" aria-label={th.confirmClear}>
              <span>{th.clearQuestion}</span>
              <Button variant="danger" size="sm" busy={busy === 'clear'} onClick={clear}>
                {th.clear}
              </Button>
              <Button variant="secondary" size="sm" onClick={() => setConfirm(false)}>
                {t.common.cancel}
              </Button>
            </div>
          ) : (
            <Button variant="secondary" size="sm" icon={<Trash2 size={15} aria-hidden="true" />} onClick={() => setConfirm(true)}>
              {th.clearAll}
            </Button>
          ))}
      </PageHead>

      {error && (
        <p className={styles.formError} role="alert">
          {error}
        </p>
      )}

      {rows.length === 0 ? (
        <EmptyState
          icon={History}
          title={snap.status === 'error' ? th.unavailable : th.empty}
          text={snap.status === 'error' ? errorText(snap.error, 'general') : th.emptyText}
          action={
            <Link to="/films" viewTransition className={buttonClass('secondary', 'md')}>
              {t.shell.browseFilms}
            </Link>
          }
        />
      ) : (
        <div className={styles.timeline}>
          {days.map((d) => {
            const group = rows.filter((h) => dayOf(h.watched_at) === d)
            if (!group.length) return null
            return (
              <section key={d} className={styles.day} aria-labelledby={`day-${d}`}>
                <h2 id={`day-${d}`} className={styles.dayLabel}>
                  {t.account.history.days[d]}
                </h2>
                <ol className={styles.rows}>
                  {group.map((h) => (
                    <ServerRow key={h.id} h={h} order={Math.min(rows.indexOf(h), 12)} onRemove={() => remove(h.id)} />
                  ))}
                </ol>
              </section>
            )
          })}
          {page?.next_cursor && (
            <div className={styles.moreRow}>
              <Button variant="secondary" size="md" busy={busy === 'more'} onClick={more}>
                {th.more}
              </Button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

export function HistoryPage() {
  return useOnServer() ? <ServerHistory /> : <DemoHistory />
}

function DemoHistory() {
  const [gone, setGone] = useState<Set<string>>(() => new Set())
  const [confirm, setConfirm] = useState(false)
  const rows = history.filter((h) => !gone.has(h.key))
  const devices = new Set(rows.map((h) => h.device)).size
  const th = t.account.history

  return (
    <div className={styles.page}>
      <PageHead
        title={th.title}
        sub={rows.length ? th.demoCount(rows.length, devices) : th.none}
      >
        {rows.length > 0 &&
          (confirm ? (
            <div className={styles.confirm} role="group" aria-label={t.common.confirm}>
              <span>{th.demoClearQuestion}</span>
              <button
                className={styles.danger}
                onClick={() => {
                  setGone(new Set(history.map((h) => h.key)))
                  setConfirm(false)
                }}
              >
                {th.clear}
              </button>
              <button className={styles.ghost} onClick={() => setConfirm(false)}>
                {t.common.cancel}
              </button>
            </div>
          ) : (
            <button className={styles.ghost} onClick={() => setConfirm(true)}>
              <Trash2 size={15} aria-hidden="true" />
              {th.clearAll}
            </button>
          ))}
      </PageHead>

      {rows.length === 0 ? (
        <div className={styles.empty}>
          <span className={styles.emptyIcon} aria-hidden="true">
            <History size={30} strokeWidth={1.5} />
          </span>
          <p className={styles.emptyTitle}>{th.empty}</p>
          <p className={styles.emptyText}>{th.demoEmptyText}</p>
        </div>
      ) : (
        <div className={styles.timeline}>
          {days.map((d) => {
            const group = rows.filter((h) => h.day === d)
            if (!group.length) return null
            return (
              <section key={d} className={styles.day} aria-labelledby={`day-${d}`}>
                <h2 id={`day-${d}`} className={styles.dayLabel}>
                  {t.account.history.days[d]}
                </h2>
                <ol className={styles.rows}>
                  {group.map((h) => (
                    <Row key={h.key} h={h} order={Math.min(rows.indexOf(h), 12)} onRemove={() => setGone((g) => new Set(g).add(h.key))} />
                  ))}
                </ol>
              </section>
            )
          })}
        </div>
      )}
    </div>
  )
}
