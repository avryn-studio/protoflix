import type { Job } from '../../data/types'

/** A job as the jobs page shows it: its label in words, and what groups it with the others of its pass. */
export type JobView = Job & { serverType: string; path?: string; short?: string; libraryId?: string; libraryName?: string; at?: number }

/** A row of the list: one job, or the finished steps of one pass over a library (a scan and what followed). */
export type Row = { kind: 'job'; job: JobView } | { kind: 'run'; id: string; library: string; jobs: JobView[] }

/** Steps of one pass: finished, same library, started within this of each other. */
const RUN_GAP = 15 * 60_000

/**
 * Failures and work in progress stay one row each, on top: they are what an admin acts on.
 * Finished jobs of one pass over a library (scan, identification, analysis, TMDB details)
 * become one row, unfolded on demand; a lone finished job stays a row of its own.
 */
export function groupRuns(jobs: JobView[]): Row[] {
  const done = (j: JobView) => j.state === 'succeeded' || j.state === 'cancelled'
  const loud: Row[] = jobs.filter((j) => !done(j)).map((job) => ({ kind: 'job' as const, job }))
  // Finished jobs, by library (passes over two libraries at once interleave in time), then cut
  // where more than RUN_GAP separates two of them.
  const byLibrary = new Map<string, JobView[]>()
  const quiet: { row: Row; at: number }[] = []
  for (const j of jobs.filter(done)) {
    if (!j.libraryId || !j.libraryName) quiet.push({ row: { kind: 'job', job: j }, at: j.at ?? 0 })
    else byLibrary.set(j.libraryId, [...(byLibrary.get(j.libraryId) ?? []), j])
  }
  for (const list of byLibrary.values()) {
    let run: JobView[] = []
    const flush = () => {
      if (run.length > 1) quiet.push({ row: { kind: 'run', id: `run-${run[0].id}`, library: run[0].libraryName!, jobs: run }, at: run[0].at ?? 0 })
      else if (run.length === 1) quiet.push({ row: { kind: 'job', job: run[0] }, at: run[0].at ?? 0 })
      run = []
    }
    for (const j of list) {
      const last = run[run.length - 1]
      if (last && Math.abs((last.at ?? 0) - (j.at ?? 0)) > RUN_GAP) flush()
      run.push(j)
    }
    flush()
  }
  // Newest first, as the list came.
  return [...loud, ...quiet.sort((a, b) => b.at - a.at).map((x) => x.row)]
}


/** The job's work, to know when a later run of it has made up for a failure: its type and what it works on. */
type Work = { type: string; state: string; created_at: string; subject?: { id: string } | null; label_params?: Record<string, string> }
const workKey = (j: Work) => `${j.type} ${j.subject?.id ?? JSON.stringify(j.label_params ?? {})}`

/**
 * The failures still to handle: those that no later successful run of the same work (same type,
 * same library or source) has made up for. A scan that failed yesterday and succeeded since is
 * no longer something to act on, here or on the overview.
 */
export function stillFailing<J extends Work>(failed: J[], others: Work[]): J[] {
  const lastSuccess = new Map<string, number>()
  for (const j of others) {
    if (j.state !== 'succeeded') continue
    const k = workKey(j)
    lastSuccess.set(k, Math.max(lastSuccess.get(k) ?? 0, Date.parse(j.created_at)))
  }
  return failed.filter((f) => (lastSuccess.get(workKey(f)) ?? 0) <= Date.parse(f.created_at))
}
