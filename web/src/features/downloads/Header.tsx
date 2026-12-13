import { AlertTriangle, Pause, Play, Settings2, Zap } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { formatNumber, t } from '../../i18n'
import { Segmented } from '../admin/ui'
import styles from './Downloads.module.css'
import { isOut, quotaSpent, quotaText, seenAt, stateText } from './hosts'
import type { Host } from './inspect'
import { duration, rate, size } from './model'
import { Curve } from './visuals'

export type QueueStats = { rate: number; peak: number; active: number; waiting: number; remainingMb: number; eta: number }

type Props = {
  /** Total rates, oldest first, for the curve behind the title. */
  throughput: number[]
  debridConnected: boolean
  /**
   * Mega-Debrid's hosts and their states (the server's list, or the demo's
   * sample); null or empty: not known, and the card is not a button.
   */
  hosts: Host[] | null
  isAdmin: boolean
  scope: 'mine' | 'all'
  onScope: (s: 'mine' | 'all') => void
  onPauseAll: () => void
  onResumeAll: () => void
  stats: QueueStats
}

/** The page's head: what moves now, and the actions on the whole queue. */
/** Names of unavailable hosts said in the page's head; the rest behind the list. */
const DOWN_SHOWN = 6

export function Header({ throughput, debridConnected, hosts, isAdmin, scope, onScope, onPauseAll, onResumeAll, stats }: Props) {
  const [hostsOpen, setHostsOpen] = useState(false)
  const all = hosts ?? []
  const listed = all.length > 0
  const out = all.filter(isOut)
  const refused = all.filter((h) => h.status === 'refused')
  const down = all.filter((h) => h.status === 'down')
  const tx = t.downloads.header
  const state = (
    <>
      <span className={styles.debridCardMark} aria-hidden="true">
        <Zap size={14} />
      </span>
      <span className={styles.debridCardText}>
        {/* i18n-ignore: brand */}
        <b>Mega-Debrid</b>
        <small>
          {debridConnected ? (
            <>
              <span className={styles.debridDot} aria-hidden="true" /> {tx.connected}
            </>
          ) : (
            tx.notConnected
          )}
        </small>
      </span>
    </>
  )

  return (
    <section className={styles.hero} aria-label={tx.activity}>
      <span className={styles.heroCurveClip} aria-hidden="true">
        <Curve values={throughput} height={60} className={styles.heroCurve} />
      </span>
      <div className={styles.heroTop}>
        <h1 className={styles.title}>{t.downloads.title}</h1>
        <div className={styles.headTools}>
          <div className={styles.debridWrap}>
            {listed ? (
              <button className={styles.debridCard} data-on={debridConnected || undefined} aria-expanded={hostsOpen} onClick={() => setHostsOpen((o) => !o)}>
                {state}
                {debridConnected && out.length > 0 && (
                  <span className={styles.outage} title={tx.unavailable(out.map((h) => h.name).join(', '), out.length)}>
                    <AlertTriangle size={12} aria-hidden="true" /> {out.length}
                  </span>
                )}
              </button>
            ) : (
              <span className={styles.debridCard} data-on={debridConnected || undefined}>
                {state}
              </span>
            )}
            {listed && hostsOpen && (
              <div className={styles.hosts} role="dialog" aria-label={tx.hosts}>
                <p className={styles.hostsHead}>
                  {tx.hosts}
                  <small>{tx.hostsCount(all.length, out.length)}</small>
                </p>
                <ul className={styles.hostList}>
                  {[...all]
                    .sort((a, b) => (isOut(a) ? 0 : 1) - (isOut(b) ? 0 : 1))
                    .map((h) => (
                      <li key={h.host} data-status={h.status}>
                        <span className={styles.hostDot} aria-hidden="true" />
                        <span className={styles.hostName}>{h.name}</span>
                        <span className={styles.hostState}>{stateText(h)}</span>
                        <span className={styles.hostQuota} data-spent={quotaSpent(h) || undefined}>
                          {quotaText(h)}
                        </span>
                      </li>
                    ))}
                </ul>
                <p className={styles.hostsNote}>{tx.hostsNote}</p>
                {isAdmin && (
                  <Link to="/admin/modules?module=debrid.megadebrid" viewTransition className={styles.hostsLink}>
                    <Settings2 size={14} aria-hidden="true" /> {tx.debridSettings}
                  </Link>
                )}
              </div>
            )}
          </div>
          {isAdmin && (
            <>
              <Segmented
                label={tx.scope}
                value={scope}
                onChange={onScope}
                options={[
                  { id: 'mine', label: tx.mine },
                  { id: 'all', label: tx.all },
                ]}
              />
              <Link to="/admin/modules?module=downloads" viewTransition className={buttonClass('secondary', 'sm')}>
                <Settings2 size={15} aria-hidden="true" /> {tx.moduleSettings}
              </Link>
            </>
          )}
        </div>
      </div>
      {/* The hosts it had no server for: seen by the server's own downloads, whatever its list says. */}
      {debridConnected && refused.length > 0 && (
        <p className={styles.outageLine} role="status">
          <AlertTriangle size={15} aria-hidden="true" />
          <span>
            {tx.refusedNow}{' '}
            {refused.slice(0, DOWN_SHOWN).map((h, i) => (
              <span key={h.host}>
                {i > 0 && ', '}
                <b>{h.name}</b> ({h.refusedAt ? seenAt(h.refusedAt) : stateText(h)})
              </span>
            ))}
            {refused.length > DOWN_SHOWN && (
              <>
                {' '}
                <button type="button" className={styles.outageMore} onClick={() => setHostsOpen(true)}>
                  {tx.downMore(refused.length - DOWN_SHOWN)}
                </button>
              </>
            )}
            . {tx.refusedWait(refused.length)}
          </span>
        </p>
      )}
      {/* The hosts Mega-Debrid does not serve now, said where nobody has to look for them. */}
      {debridConnected && down.length > 0 && (
        <p className={styles.outageLine} role="status">
          <AlertTriangle size={15} aria-hidden="true" />
          <span>
            {tx.downNow(down.length)}{' '}
            {down.slice(0, DOWN_SHOWN).map((h, i) => (
              <span key={h.host}>
                {i > 0 && ', '}
                <b>{h.name}</b>
              </span>
            ))}
            {down.length > DOWN_SHOWN && (
              <>
                {' '}
                <button type="button" className={styles.outageMore} onClick={() => setHostsOpen(true)}>
                  {tx.downMore(down.length - DOWN_SHOWN)}
                </button>
              </>
            )}
            . {tx.downDirect(down.length)}
          </span>
        </p>
      )}
      {/* Pause and resume all: only when there is something to pause or resume. */}
      {stats.active + stats.waiting > 0 && (
        <div className={styles.globals}>
          <Button variant="secondary" size="sm" onClick={onPauseAll}>
            <Pause size={14} aria-hidden="true" /> {tx.pauseAll}
          </Button>
          <Button variant="secondary" size="sm" onClick={onResumeAll}>
            <Play size={14} aria-hidden="true" /> {tx.resumeAll}
          </Button>
        </div>
      )}
      <div className={styles.stats}>
        <div className={styles.bigStat}>
          <span className={styles.bigValue}>
            <span className="tabular">{formatNumber(stats.rate, 1)}</span>
            <small>{tx.rateUnit}</small>
          </span>
          <span className={styles.statLabel}>
            <span className={styles.pulse} aria-hidden="true" /> {tx.rate}
            {stats.peak > 0 && tx.peak(rate(stats.peak))}
          </span>
        </div>
        <div className={styles.stat}>
          <b className="tabular">{stats.active}</b>
          <span>{tx.active}</span>
        </div>
        <div className={styles.stat}>
          <b className="tabular">{stats.waiting}</b>
          <span>{tx.waiting}</span>
        </div>
        <div className={styles.stat}>
          <b className="tabular">{stats.remainingMb > 0 ? size(stats.remainingMb) : '—'}</b>
          <span>{tx.remaining}</span>
        </div>
        <div className={styles.stat}>
          <b className="tabular">{stats.eta ? duration(stats.eta) : '—'}</b>
          <span>{tx.untilDone}</span>
        </div>
      </div>
    </section>
  )
}
