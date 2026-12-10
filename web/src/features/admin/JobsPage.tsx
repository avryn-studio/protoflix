import { ChevronDown, ChevronRight, Download, Fingerprint, Gauge, HardDriveDownload, ImageIcon, ListChecks, Radio, RotateCcw, ScanLine, Search, Smartphone, Sparkles, Trash2, X } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { CSSProperties } from 'react'
import type { Job, JobState, JobType } from '../../data/types'
import { jobsApi, recurringTypes, useServerJobs, useServerLibraries } from '../../lib/serverAdmin'
import type { ApiJob, ApiLibrary } from '../../lib/serverAdmin'
import { jobLabel, lastSegment, libraryOf } from '../../lib/jobLabel'
import { groupRuns, stillFailing } from './jobRuns'
import type { JobView, Row } from './jobRuns'
import styles from './JobsPage.module.css'
import { fmtDuration } from './format'
import { useLiveJobs } from './live'
import { KeepFailed } from './KeepFailed'
import { ConfirmActions, JobStatePill, PageHeader, Segmented } from './ui'
import { errorText } from '../../api/errors'
import { jobsByStateResource, moreJobs } from '../../api/resources/admin'
import { invalidate, peek, put, useResourceIf } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Switch } from '../../design/primitives/Switch'
import { formatList, formatTime, t } from '../../i18n'
import { JobDetail } from './JobDetail'

/** The states each paged filter reads on the server. */
const STATES = { problems: 'failed,dead_letter', done: 'succeeded,cancelled' } // i18n-ignore: job states

const typeIcon: Record<JobType, LucideIcon> = {
  scan: ScanLine,
  analysis: ListChecks,
  metadata: Sparkles,
  fingerprint: Fingerprint,
  cleanup: Trash2,
  artwork: ImageIcon,
  probe: HardDriveDownload,
  tv: Radio,
  download: Download,
  offline: Smartphone,
  bench: Gauge,
}
const typeMeta = (type: JobType) => ({ label: t.server.jobs.types[type], icon: typeIcon[type] })

/** Server job types, folded onto the screen's families. */
function familyOf(type: string): JobType {
  if (type === 'library.scan' || type === 'library.scan_all') return 'scan' // i18n-ignore: job types
  if (type === 'library.probe_sources') return 'probe' // i18n-ignore: job type
  if (type.startsWith('livetv.')) return 'tv'
  if (type.startsWith('maintenance.')) return 'cleanup'
  // A download or a copy for a phone is not an analysis of the files.
  if (type.startsWith('downloads.')) return 'download'
  if (type.startsWith('offline.')) return 'offline'
  if (type === 'transcoding.bench') return 'bench' // i18n-ignore: job type
  if (type.includes('metadata')) return 'metadata'
  if (type.includes('artwork')) return 'artwork'
  return 'analysis'
}

function fromServer(j: ApiJob, libs: ApiLibrary[] | null): JobView {
  const { label, path, short } = jobLabel(j, libs)
  return {
    path,
    short,
    libraryId: libraryOf(j, libs)?.id ?? j.subject?.library_id,
    // A library deleted since keeps a name: its folder's, or the one its job gave.
    libraryName: libraryOf(j, libs)?.name ?? (j.label_params?.path ? lastSegment(j.label_params.path) : j.label_params?.library),
    at: Date.parse(j.created_at),
    id: j.id,
    type: familyOf(j.type),
    serverType: j.type,
    label,
    state: j.state,
    attempts: j.attempts,
    maxAttempts: j.max_attempts,
    createdAt: formatTime(j.created_at),
    durationMs: j.duration_ms ?? undefined,
    progress: j.progress ?? undefined,
    error: j.error ? { code: j.error.code, message: j.error.message } : undefined,
  }
}

type Filter = 'all' | 'active' | 'problems' | 'done'

const match: Record<Filter, (s: JobState) => boolean> = {
  all: () => true,
  active: (s) => s === 'running' || s === 'queued' || s === 'retry_wait',
  problems: (s) => s === 'failed' || s === 'dead_letter',
  done: (s) => s === 'succeeded' || s === 'cancelled',
}

const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()

/** Attempts as dots: filled = used, red = the attempts that failed. */
function Attempts({ job }: { job: Job }) {
  const failed = job.error ? job.attempts : 0
  return (
    <span className={styles.attempts} aria-label={t.server.jobs.attemptsOf(job.attempts, job.maxAttempts)}>
      {Array.from({ length: job.maxAttempts }, (_, i) => (
        <span
          key={i}
          className={styles.attempt}
          data-used={i < job.attempts || undefined}
          data-failed={i < failed || undefined}
        />
      ))}
    </span>
  )
}

function JobRow({
  job,
  order,
  onAction,
  onOpen,
}: {
  job: JobView
  order: number
  onAction?: (kind: 'retry' | 'cancel' | 'remove') => void
  /** A server job: its detail opens in a panel (attempts from the server). */
  onOpen?: () => void
}) {
  const [open, setOpen] = useState(false)
  const { icon: Icon, label } = typeMeta(job.type)
  const tj = t.server.jobs
  const expandable = !!job.error && !onOpen
  const problem = job.state === 'failed' || job.state === 'dead_letter'

  return (
    <li className={styles.row} data-open={open || undefined} data-problem={problem || undefined} style={{ '--i': order } as CSSProperties}>
      <div className={styles.line}>
        <span className={styles.typeIcon} data-type={job.type} aria-hidden="true">
          <Icon size={17} strokeWidth={1.8} />
        </span>

        <div className={styles.main}>
          <p className={styles.label} title={job.path}>
            {job.label}
          </p>
          <p className={styles.sub}>
            <span>{label}</span>
            <span className={styles.dot} aria-hidden="true" />
            <span>{tj.createdAt(job.createdAt)}</span>
          </p>
          {job.state === 'running' && job.progress !== undefined && (
            <div className={styles.progress} aria-label={tj.progress(Math.round(job.progress * 100))}>
              <span style={{ transform: `scaleX(${job.progress})` }} />
            </div>
          )}
        </div>

        <Attempts job={job} />
        <span className={`${styles.duration} tabular`}>{job.durationMs ? fmtDuration(job.durationMs) : '—'}</span>
        <JobStatePill state={job.state} />

        <div className={styles.actions}>
          {problem && (
            <button className={styles.retry} onClick={() => onAction?.('retry')}>
              <RotateCcw size={13} aria-hidden="true" />
              {tj.retry}
            </button>
          )}
          {/* A failure nobody will retry: set aside, for good. */}
          {problem && onAction && (
            <button className={styles.remove} onClick={() => onAction('remove')} aria-label={tj.removeOf(job.label)} title={tj.remove}>
              <Trash2 size={15} aria-hidden="true" />
            </button>
          )}
          {match.active(job.state) && (
            <button className={styles.cancel} onClick={() => onAction?.('cancel')}>
              <X size={13} aria-hidden="true" />
              {t.common.cancel}
            </button>
          )}
          {onOpen && (
            <button className={styles.expand} aria-label={tj.detailOf(job.label)} onClick={onOpen}>
              <ChevronRight size={16} aria-hidden="true" />
            </button>
          )}
          {expandable && (
            <button
              className={styles.expand}
              aria-expanded={open}
              aria-label={open ? tj.hideDetail : tj.showDetail}
              onClick={() => setOpen((o) => !o)}
            >
              <ChevronDown size={16} aria-hidden="true" />
            </button>
          )}
        </div>
      </div>

      {expandable && (
        <div className={styles.detailWrap}>
          <div className={styles.detail}>
            <div className={styles.error}>
              <code className={styles.code}>{job.error!.code}</code>
              <p>{job.error!.message}</p>
            </div>
            <ol className={styles.timeline}>
              {Array.from({ length: job.attempts }, (_, i) => (
                <li key={i}>
                  <span className={styles.tlMark} aria-hidden="true" />
                  {tj.attempt(i + 1)}
                  <span className={styles.tlState}>{tj.failure}</span>
                </li>
              ))}
              {job.state === 'retry_wait' && (
                <li data-next>
                  <span className={styles.tlMark} aria-hidden="true" />
                  {tj.nextPlanned}
                  <span className={styles.tlState}>{tj.backoff}</span>
                </li>
              )}
              {job.state === 'dead_letter' && (
                <li data-dead>
                  <span className={styles.tlMark} aria-hidden="true" />
                  {tj.gaveUp(job.maxAttempts)}
                </li>
              )}
            </ol>
          </div>
        </div>
      )}
    </li>
  )
}

function RunRow({ run, order, onOpen }: { run: Extract<Row, { kind: 'run' }>; order: number; onOpen?: (id: string) => void }) {
  const [open, setOpen] = useState(false)
  const tj = t.server.jobs
  const cancelled = run.jobs.some((j) => j.state === 'cancelled')
  const total = run.jobs.reduce((n, j) => n + (j.durationMs ?? 0), 0)
  // The steps in the order they ran (the list is newest first).
  const steps = [...new Set(run.jobs.map((j) => j.short ?? j.label))].reverse()
  return (
    <li className={styles.row} style={{ '--i': order } as CSSProperties}>
      <div className={styles.line}>
        <span className={styles.typeIcon} data-type="scan" aria-hidden="true">
          <ListChecks size={17} strokeWidth={1.8} />
        </span>
        <div className={styles.main}>
          <p className={styles.label}>{tj.run(run.library)}</p>
          <p className={styles.sub}>
            <span>{tj.steps(run.jobs.length, formatList(steps))}</span>
            <span className={styles.dot} aria-hidden="true" />
            <span>{tj.createdAt(run.jobs[run.jobs.length - 1].createdAt)}</span>
          </p>
        </div>
        <span />
        <span className={`${styles.duration} tabular`}>{total ? fmtDuration(total) : '—'}</span>
        <JobStatePill state={cancelled ? 'cancelled' : 'succeeded'} />
        <div className={styles.actions}>
          <button
            className={styles.expand}
            aria-expanded={open}
            aria-label={open ? tj.hideSteps(run.library) : tj.showSteps(run.library)}
            onClick={() => setOpen((o) => !o)}
          >
            <ChevronDown size={16} aria-hidden="true" />
          </button>
        </div>
      </div>
      {open && (
        <ul className={styles.steps}>
          {run.jobs.map((j, i) => (
            <JobRow key={j.id} job={j} order={i} onOpen={onOpen ? () => onOpen(j.id) : undefined} />
          ))}
        </ul>
      )}
    </li>
  )
}

export function JobsPage() {
  const demo = useLiveJobs()
  const server = useServerJobs()
  const { libraries } = useServerLibraries()
  const [filter, setFilter] = useState<Filter>('all')
  const [openId, setOpenId] = useState<string | null>(null)
  const [loadingMore, setLoadingMore] = useState(false)
  // Failures and finished jobs are read by state on the server: however many automatic jobs ran
  // since, they stay reachable (the recent list holds 200). The others come from the recent list.
  const live = !!server.jobs
  const problems = useResourceIf(live, jobsByStateResource, STATES.problems)
  const done = useResourceIf(live && filter === 'done', jobsByStateResource, STATES.done)
  // A failure a later success of the same work made up for is no longer to handle (jobRuns.ts).
  const open = useMemo(() => (problems.data ? stillFailing(problems.data.items, server.jobs ?? []) : undefined), [problems.data, server.jobs])
  const paged = filter === 'problems' ? problems : filter === 'done' ? done : null
  const pagedItems = filter === 'problems' ? open : filter === 'done' ? done.data?.items : undefined
  const source = useMemo((): ApiJob[] | null => (!live ? null : filter === 'problems' || filter === 'done' ? (pagedItems ?? []) : server.jobs), [live, filter, pagedItems, server.jobs])
  const [query, setQuery] = useState('')
  const [showRecurring, setShowRecurring] = useState(false)
  const [error, setError] = useState('')
  const all = useMemo((): JobView[] => (source ? source.map((j) => fromServer(j, libraries)) : demo.map((j) => ({ ...j, serverType: '' }))), [source, demo, libraries])
  const raw = useMemo(() => new Map([...(server.jobs ?? []), ...(problems.data?.items ?? []), ...(done.data?.items ?? [])].map((j) => [j.id, j])), [server.jobs, problems.data, done.data])
  const opened = openId ? raw.get(openId) : undefined
  const openedRow = opened ? fromServer(opened, libraries) : undefined
  // The server's own periodic work (source probe every 2 min, daily
  // reconciliation, purges) would drown the screen: hidden unless asked.
  const recurring = all.filter((j) => recurringTypes.has(j.serverType))
  const jobs = showRecurring ? all : all.filter((j) => !recurringTypes.has(j.serverType))

  const act = (id: string, kind: 'retry' | 'cancel' | 'remove') => {
    if (!server.jobs) return
    setError('')
    ;(kind === 'retry' ? jobsApi.retry(id) : kind === 'cancel' ? jobsApi.cancel(id) : jobsApi.remove(id))
      .then(() => {
        if (kind === 'remove' && openId === id) setOpenId(null)
        server.reload()
        invalidate(jobsByStateResource)
      })
      .catch((e) => setError(errorText(e, 'general')))
  }

  // Every failure kept, set aside at once; asked first, since none can be retried after.
  const [confirmClear, setConfirmClear] = useState(false)
  const clearFailed = () => {
    setConfirmClear(false)
    setError('')
    jobsApi
      .clearFailed()
      .then(() => {
        setOpenId(null)
        server.reload()
        invalidate(jobsByStateResource)
      })
      .catch((e) => setError(errorText(e, 'general')))
  }

  const more = async () => {
    const key = filter === 'problems' ? STATES.problems : STATES.done
    const view = peek(jobsByStateResource, key)
    if (!view) return
    setLoadingMore(true)
    try {
      put(jobsByStateResource, [key], await moreJobs(view))
    } catch (e) {
      setError(errorText(e, 'general'))
    } finally {
      setLoadingMore(false)
    }
  }
  const hasMore = !!paged?.data && Object.values(paged.data.cursors).some(Boolean)

  const rows = useMemo(() => {
    const q = fold(query.trim())
    return jobs.filter(
      (j) => match[filter](j.state) && (!q || fold(j.label).includes(q) || j.id.includes(q) || fold(typeMeta(j.type).label).includes(q)),
    )
  }, [jobs, filter, query])

  // A search looks at each job; otherwise, one row per pass over a library.
  const grouped = useMemo(
    (): Row[] => (query.trim() ? rows.map((job) => ({ kind: 'job' as const, job })) : groupRuns(rows)),
    [rows, query],
  )

  const visible = (list: ApiJob[]) => list.filter((j) => showRecurring || !recurringTypes.has(j.type)).length
  const count = (f: Filter) =>
    live && f === 'problems' && open
      ? visible(open)
      : live && f === 'done' && done.data
        ? visible(done.data.items)
        : (live ? (server.jobs ?? []).map((j) => fromServer(j, libraries)).filter((j) => showRecurring || !recurringTypes.has(j.serverType)) : jobs).filter((j) => match[f](j.state)).length
  const tj = t.server.jobs

  return (
    <>
      <PageHeader
        title={tj.title}
        description={tj.description}
      />

      <div className={styles.toolbar}>
        <Segmented
          label={tj.filter}
          value={filter}
          onChange={setFilter}
          options={[
            { id: 'all', label: tj.filters.all, count: count('all') },
            { id: 'active', label: tj.filters.active, count: count('active') },
            { id: 'problems', label: tj.filters.problems, count: count('problems'), alert: count('problems') > 0 },
            { id: 'done', label: tj.filters.done, count: count('done') },
          ]}
        />
        <label className={styles.search}>
          <Search size={16} aria-hidden="true" />
          <input
            type="search"
            placeholder={tj.search}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            aria-label={tj.filter}
          />
        </label>
        {recurring.length > 0 && (
          <label className={styles.auto}>
            <Switch size="sm" checked={showRecurring} onChange={setShowRecurring} />
            {tj.automatic} <span className="tabular">({recurring.length})</span>
          </label>
        )}
      </div>
      {error && (
        <p className={styles.errorLine} role="alert">
          {error}
        </p>
      )}

      {live && filter === 'problems' && (
        <div className={styles.clearBar}>
          <KeepFailed />
          {(problems.data?.items.length ?? 0) === 0 ? null : confirmClear ? (
            <>
              <p role="alert">{tj.clearFailedConfirm}</p>
              <ConfirmActions confirm={tj.clearFailed} onConfirm={clearFailed} onCancel={() => setConfirmClear(false)} back={() => document.getElementById('jobs-clear-failed')} />
            </>
          ) : (
            <Button id="jobs-clear-failed" variant="secondary" size="sm" icon={<Trash2 size={15} aria-hidden="true" />} onClick={() => setConfirmClear(true)}>
              {tj.clearFailed}
            </Button>
          )}
        </div>
      )}

      {rows.length > 0 && (
        <div className={styles.head} aria-hidden="true">
          <span>{tj.head.job}</span>
          <span>{tj.head.attempts}</span>
          <span>{tj.head.duration}</span>
          <span>{tj.head.state}</span>
          <span />
        </div>
      )}
      <ul className={styles.list} key={`${filter}-${query}`}>
        {grouped.map((r, i) =>
          r.kind === 'run' ? (
            <RunRow key={r.id} run={r} order={Math.min(i, 8)} onOpen={live ? setOpenId : undefined} />
          ) : (
            <JobRow
              key={r.job.id}
              job={r.job}
              order={Math.min(i, 8)}
              onAction={live ? (k) => act(r.job.id, k) : undefined}
              onOpen={live ? () => setOpenId(r.job.id) : undefined}
            />
          ),
        )}
        {rows.length === 0 && (
          <li className={styles.empty}>
            <span className={styles.emptyIcon} aria-hidden="true">
              <ListChecks size={24} strokeWidth={1.6} />
            </span>
            {filter === 'all' && !query ? (
              <>
                <b>{tj.emptyTitle}</b>
                <span>{tj.emptyHint}</span>
                {recurring.length > 0 && !showRecurring && (
                  <button className={styles.emptyAction} onClick={() => setShowRecurring(true)}>
                    {tj.showAutomatic(recurring.length)}
                  </button>
                )}
              </>
            ) : (
              <>
                <b>{tj.noMatch}</b>
                <span>{query ? tj.nothingFor(query) : tj.nothingInFilter}</span>
                <button
                  className={styles.emptyAction}
                  onClick={() => {
                    setFilter('all')
                    setQuery('')
                  }}
                >
                  {tj.showAll}
                </button>
              </>
            )}
          </li>
        )}
      </ul>
      {hasMore && (
        <div className={styles.more}>
          <Button variant="secondary" size="md" busy={loadingMore} onClick={more}>
            {tj.more}
          </Button>
        </div>
      )}
      {opened && openedRow && (
        <JobDetail job={opened} label={openedRow.label} path={openedRow.path} onClose={() => setOpenId(null)} onAction={(k) => act(opened.id, k)} />
      )}
    </>
  )
}
