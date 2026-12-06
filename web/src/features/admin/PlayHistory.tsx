import { ArrowRight, ChevronDown, Globe, House } from 'lucide-react'
import { lazy, Suspense, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { invalidate, useResource, useResourceIf } from '../../api/store'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { Select } from '../../design/primitives/Field'
import { toast } from '../../design/primitives/toast'
import { historyApi, historySettingsResource, playEventsResource, playHistoryResource } from '../../api/resources/admin'
import type { FinishedPlay, PlayEvent } from '../../api/resources/admin'
import { planReason } from '../../api/errors'
import { formatInstant, formatRelative, t } from '../../i18n'
import { fmtTime } from '../player/playback'
import { ConfirmActions, ModePill } from './ui'
import styles from './PlayHistory.module.css'
import { useActiveModules } from '../../lib/catalog'

const DoctorPanel = lazy(() => import('../doctor/DoctorPanel').then((m) => ({ default: m.DoctorPanel })))

/*
 * Finished plays, newest first: what the server did with each file (the
 * mode and its first reason, said for an administrator), who watched on
 * what, and where they stopped. A play opens onto its timeline (start,
 * pauses, buffering, the processor taking over, the end), read on demand.
 */

const where = (p: FinishedPlay) => {
  const e = p.episode
  if (!e?.season || !e.number) return ''
  return e.untitled || !e.title ? t.catalog.library.episodeOnly(e.season, e.number) : t.catalog.library.episode(e.season, e.number, e.title)
}

const titleOf = (p: FinishedPlay) => (p.private ? t.server.sessions.privateContent : p.title)

const endOf = (code: string) => t.server.history.ends[code] ?? t.server.history.ended

function Timeline({ play }: { play: FinishedPlay }) {
  const ev = useResource(playEventsResource, play.id)
  const th = t.server.history
  const items = ev.data?.items ?? []
  if (ev.status === 'loading' && !ev.data) return <p className={styles.note}>{t.common.loading}</p>
  if (!items.length) return <p className={styles.note}>{th.noTimeline}</p>
  return (
    <div className={styles.detail}>
      {play.reasons.length > 1 && (
        <ul className={styles.reasons}>
          {play.reasons.map((r, i) => (
            <li key={`${r.code}-${i}`}>{planReason(r, 'device')}</li>
          ))}
        </ul>
      )}
      <ol className={styles.events} aria-label={th.timeline}>
        {items.map((e: PlayEvent, i) => (
          <li key={`${e.at}-${i}`} className={styles.event} data-kind={e.kind} style={{ '--i': Math.min(i, 16) } as CSSProperties}>
            <span className={styles.eventDot} aria-hidden="true" />
            <span className={styles.eventTime}>{formatInstant(e.at)}</span>
            <span className={styles.eventName}>
              {th.events[e.kind] ?? e.kind}
              {e.kind === 'ended' && e.detail ? ` · ${endOf(e.detail)}` : ''}
              {e.kind === 'client_error' && e.detail ? ` · ${e.detail}` : ''}
            </span>
            <span className={styles.eventAt}>{th.at(fmtTime(e.position_ms / 1000))}</span>
          </li>
        ))}
      </ol>
    </div>
  )
}

function Row({ play, order }: { play: FinishedPlay; order: number }) {
  const [open, setOpen] = useState(false)
  const doctorOn = useActiveModules().has('playback.doctor') // i18n-ignore: module id
  const th = t.server.history
  const reason = play.reasons[0] ? planReason(play.reasons[0], 'device') : undefined
  const progress = play.duration_ms ? Math.min(1, play.position_ms / play.duration_ms) : 0
  const Net = play.network === 'remote' ? Globe : House
  return (
    <li className={styles.row} data-open={open || undefined} style={{ '--i': Math.min(order, 12) } as CSSProperties}>
      <button className={styles.head} aria-expanded={open} aria-label={th.show(titleOf(play))} onClick={() => setOpen((o) => !o)}>
        <span className={styles.mode}>
          <ModePill mode={play.mode} videoKept={play.video_kept} />
        </span>
        <span className={styles.what}>
          <span className={styles.title}>
            {titleOf(play)}
            {where(play) && <span className={styles.episode}> · {where(play)}</span>}
          </span>
          <span className={styles.who}>
            <Net size={13} aria-hidden="true" />
            {[play.account.display_name, play.device, play.network === 'remote' ? th.remote : th.local].filter(Boolean).join(' · ')}
          </span>
          {reason && <span className={styles.reason}>{reason}</span>}
        </span>
        <span className={styles.when}>
          <span>{formatRelative(play.ended_at)}</span>
          <span className={styles.track} aria-hidden="true">
            <span style={{ transform: `scaleX(${progress})` }} />
          </span>
          <span className={styles.stopped}>{th.stoppedAt(fmtTime(play.position_ms / 1000), fmtTime(play.duration_ms / 1000))}</span>
        </span>
        <ChevronDown size={16} className={styles.chevron} aria-hidden="true" />
      </button>
      {open && <Timeline play={play} />}
      {open && doctorOn && (
        <div className={styles.doctor}>
          <Suspense fallback={null}>
            <DoctorPanel sessionId={play.id} who="device" admin />
          </Suspense>
        </div>
      )}
    </li>
  )
}

const SPANS = [30, 90, 365, 730]

/** How long the history is kept, and emptying it: each destructive step said and confirmed first. */
function HistorySettings() {
  const th = t.server.history
  const current = useResource(historySettingsResource).data?.retention_days
  const [pending, setPending] = useState<{ kind: 'shorten'; days: number } | { kind: 'clear' } | null>(null)
  const [busy, setBusy] = useState(false)
  if (current === undefined) return null
  const options = [...new Set([...SPANS, ...(current ? [current] : [])])].sort((a, b) => a - b)
  const save = async (days: number | null) => {
    setBusy(true)
    try {
      await historyApi.setRetention(days)
      invalidate(historySettingsResource)
      invalidate(playHistoryResource)
      toast(th.saved)
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
      setPending(null)
    }
  }
  const clear = async () => {
    setBusy(true)
    try {
      const r = await historyApi.clear()
      invalidate(playHistoryResource)
      toast(th.cleared(r.deleted))
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
      setPending(null)
    }
  }
  const onPick = (v: string) => {
    const days = v === '' ? null : Number(v)
    // Longer (or no limit): nothing is removed, applied at once. Shorter: said first.
    if (days !== null && (current === null || days < current)) setPending({ kind: 'shorten', days })
    else void save(days)
  }
  return (
    <div className={styles.settings}>
      <div className={styles.settingsRow}>
        <label className={styles.keep}>
          <span>{th.keep}</span>
          <Select aria-label={th.keepLabel} value={current ?? ''} disabled={busy} onChange={(e) => onPick(e.target.value)}>
            <option value="">{th.forever}</option>
            {options.map((d) => (
              <option key={d} value={d}>
                {th.days(d)}
              </option>
            ))}
          </Select>
        </label>
        <Button id="history-clear" variant="ghost" size="sm" disabled={busy} onClick={() => setPending({ kind: 'clear' })}>
          {th.clear}
        </Button>
      </div>
      {pending && (
        <div className={styles.confirm} role="alert">
          <p>{pending.kind === 'clear' ? th.clearConfirm : th.shortenConfirm(th.days(pending.days))}</p>
          <ConfirmActions
            confirm={pending.kind === 'clear' ? th.clear : th.apply}
            onConfirm={() => (pending.kind === 'clear' ? void clear() : void save(pending.days))}
            onCancel={() => setPending(null)}
            back={() => document.getElementById('history-clear')}
          />
        </div>
      )}
    </div>
  )
}

/** The latest finished plays: `limit` of them, a link to the Sessions page when `more` is set, the history's settings when `manage` is. */
export function PlayHistory({ limit, more, manage, enabled = true }: { limit: number; more?: boolean; manage?: boolean; enabled?: boolean }) {
  const page = useResourceIf(enabled, playHistoryResource, limit)
  const th = t.server.history
  const items = page.data?.items ?? []
  return (
    <section className={styles.block} aria-labelledby="play-history">
      <div className={styles.blockHead}>
        <h2 id="play-history" className={styles.blockTitle}>
          {th.title}
        </h2>
        {more && items.length > 0 && (
          <Link to="/admin/sessions" viewTransition className={styles.more}>
            {th.all} <ArrowRight size={14} aria-hidden="true" />
          </Link>
        )}
      </div>
      {manage && <HistorySettings />}
      {page.status === 'error' ? (
        <p className={styles.note}>{th.failed}</p>
      ) : !page.data ? (
        <p className={styles.note}>{t.common.loading}</p>
      ) : items.length === 0 ? (
        <p className={styles.note}>{th.empty}</p>
      ) : (
        <ul className={styles.list}>
          {items.map((p, i) => (
            <Row key={p.id} play={p} order={i} />
          ))}
        </ul>
      )}
    </section>
  )
}
