import { RotateCcw, X } from 'lucide-react'
import { jobAttemptsResource } from '../../api/resources/admin'
import type { JobAttempt } from '../../api/resources/admin'
import { errorText } from '../../api/errors'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Skeleton } from '../../design/primitives/Skeleton'
import { formatDate, t } from '../../i18n'
import { jobLabel } from '../../lib/jobLabel'
import type { ApiJob } from '../../lib/serverAdmin'
import { fmtDuration } from './format'
import styles from './JobDetail.module.css'
import { JobStatePill } from './ui'

/*
 * A job's detail (lot F6): when it was asked, run and done, and each attempt
 * the queue made (GET /jobs/{id}/attempts): which worker, how long, how it
 * ended. The error is the server's own diagnosis, shown as such: this is the
 * administrator's console.
 */

const when = (iso?: string | null) => (iso ? formatDate(iso, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' }) : '—')

const span = (a: string, b?: string | null) => (b ? fmtDuration(Date.parse(b) - Date.parse(a)) : t.server.jobs.detail.running)

const outcomeLabel = (o: JobAttempt['outcome']) => t.server.jobs.detail.outcomes[o]

type Props = {
  job: ApiJob
  /** The label as the list shows it (library names instead of paths). */
  label: string
  path?: string
  onClose: () => void
  onAction: (kind: 'retry' | 'cancel') => void
}

export function JobDetail({ job, label, path, onClose, onAction }: Props) {
  const attempts = useResource(jobAttemptsResource, job.id)
  const problem = job.state === 'failed' || job.state === 'dead_letter' || job.state === 'cancelled'
  const active = job.state === 'running' || job.state === 'queued' || job.state === 'retry_wait'
  const td = t.server.jobs.detail

  return (
    <Dialog placement="side" labelledBy="job-title" onClose={onClose}>
      <div className={styles.panel}>
        <header className={styles.head}>
          <div className={styles.headText}>
            <JobStatePill state={job.state} />
            <h2 id="job-title" className={styles.title}>
              {label}
            </h2>
            <p className={styles.sub}>
              {jobLabel(job).short} · <code>{job.id}</code>
            </p>
            {path && <p className={styles.path}>{path}</p>}
          </div>
          <button className={styles.close} onClick={onClose} aria-label={t.common.close}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        <div className={styles.body}>
          <dl className={styles.facts}>
            <div>
              <dt>{td.asked}</dt>
              <dd>{when(job.created_at)}</dd>
            </div>
            <div>
              <dt>{td.started}</dt>
              <dd>{when(job.started_at)}</dd>
            </div>
            <div>
              <dt>{td.finished}</dt>
              <dd>{when(job.finished_at)}</dd>
            </div>
            <div>
              <dt>{td.duration}</dt>
              <dd className="tabular">{job.duration_ms ? fmtDuration(job.duration_ms) : '—'}</dd>
            </div>
            <div>
              <dt>{td.attempts}</dt>
              <dd className="tabular">{td.attemptsOf(job.attempts, job.max_attempts)}</dd>
            </div>
            {job.state === 'retry_wait' && (
              <div>
                <dt>{td.nextTry}</dt>
                <dd>{when(job.run_at)}</dd>
              </div>
            )}
          </dl>

          {job.held && <p className={styles.note}>{td.held}</p>}

          {job.error && (
            <section className={styles.error}>
              <h3 className={styles.h3}>{td.lastError}</h3>
              <code className={styles.code}>{job.error.code}</code>
              <p>{job.error.message}</p>
              <p className={styles.note}>{job.error.retryable === false ? td.permanent : td.transient}</p>
            </section>
          )}

          <section>
            <h3 className={styles.h3}>{td.attempts}</h3>
            {attempts.status === 'error' && !attempts.data ? (
              <p className={styles.note}>{errorText(attempts.error, 'general')}</p>
            ) : !attempts.data ? (
              <Skeleton shape="line" count={3} />
            ) : attempts.data.length === 0 ? (
              <p className={styles.note}>{td.notStarted}</p>
            ) : (
              <ol className={styles.attempts}>
                {attempts.data.map((a) => (
                  <li key={a.attempt} className={styles.attempt} data-outcome={a.outcome || 'running'}>
                    <span className={styles.mark} aria-hidden="true" />
                    <div className={styles.attemptMain}>
                      <p className={styles.attemptHead}>
                        <b>{t.server.jobs.attempt(a.attempt)}</b>
                        <span>{outcomeLabel(a.outcome)}</span>
                      </p>
                      <p className={styles.attemptMeta}>
                        {when(a.started_at)} · {span(a.started_at, a.finished_at)}
                        {a.worker && (
                          <>
                            {' · '}
                            <code>{a.worker}</code>
                          </>
                        )}
                      </p>
                      {a.error && (
                        <p className={styles.attemptError}>
                          <code>{a.error.code}</code> {a.error.message}
                        </p>
                      )}
                    </div>
                  </li>
                ))}
              </ol>
            )}
          </section>
        </div>

        {(problem || active) && (
          <footer className={styles.foot}>
            {active && (
              <Button variant="secondary" size="md" icon={<X size={15} aria-hidden="true" />} disabled={!!job.cancelling} onClick={() => onAction('cancel')}>
                {job.cancelling ? td.cancelAsked : t.common.cancel}
              </Button>
            )}
            {problem && (
              <Button variant="contrast" size="md" icon={<RotateCcw size={15} aria-hidden="true" />} onClick={() => onAction('retry')}>
                {t.server.jobs.retry}
              </Button>
            )}
          </footer>
        )}
      </div>
    </Dialog>
  )
}
