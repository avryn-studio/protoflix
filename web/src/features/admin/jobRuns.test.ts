import { describe, expect, it } from 'vitest'
import { groupRuns, stillFailing } from './jobRuns'
import type { JobView } from './jobRuns'

const at = Date.parse('2026-11-07T01:00:00Z')
const job = (id: string, state: JobView['state'], minutes: number, libraryId = 'lib_films'): JobView =>
  ({ id, state, libraryId, libraryName: libraryId === 'lib_films' ? 'Films' : 'Séries', at: at - minutes * 60_000, label: id, type: 'scan', serverType: 'library.scan', attempts: 1, maxAttempts: 3, createdAt: '' }) as JobView

describe('the jobs list', () => {
  it('shows one row per pass over a library, failures and running work first and alone', () => {
    const rows = groupRuns(
      [job('tmdb', 'succeeded', 0), job('failed', 'failed', 1), job('analyse', 'succeeded', 2), job('identify', 'succeeded', 3), job('scan', 'succeeded', 4), job('old', 'succeeded', 120)],
    )
    expect(rows.map((r) => (r.kind === 'run' ? `run:${r.library}:${r.jobs.length}` : r.job.id))).toEqual(['failed', 'run:Films:4', 'old'])
  })

  it('never mixes two libraries in one pass', () => {
    const rows = groupRuns([job('a', 'succeeded', 0, 'lib_films'), job('b', 'succeeded', 1, 'lib_series'), job('c', 'succeeded', 2, 'lib_series')])
    expect(rows.map((r) => (r.kind === 'run' ? `run:${r.library}` : r.job.id))).toEqual(['a', 'run:Séries'])
  })
})

describe('passes over two libraries at once', () => {
  it('stay one row each, though their jobs interleave', () => {
    const rows = groupRuns([job('fa', 'succeeded', 0, 'lib_films'), job('sa', 'succeeded', 1, 'lib_series'), job('fs', 'succeeded', 2, 'lib_films'), job('ss', 'succeeded', 3, 'lib_series')])
    expect(rows.map((r) => (r.kind === 'run' ? `run:${r.library}:${r.jobs.length}` : r.job.id))).toEqual(['run:Films:2', 'run:Séries:2'])
  })
})

describe('failures still to handle', () => {
  const w = (id: string, type: string, state: string, created_at: string, lib = 'lib_a') => ({ id, type, state, created_at, label_params: { library: lib } })

  it('drops a failure a later success of the same work made up for', () => {
    const failed = [w('f1', 'library.scan', 'failed', '2026-11-28T19:55:00Z'), w('f2', 'metadata.match', 'failed', '2026-11-28T19:55:00Z')]
    const later = [w('s1', 'library.scan', 'succeeded', '2026-11-29T12:14:00Z')]
    expect(stillFailing(failed, later).map((j) => j.id)).toEqual(['f2'])
  })

  it('keeps it when the success is older, or of another library', () => {
    const failed = [w('f1', 'library.scan', 'failed', '2026-11-29T10:00:00Z')]
    expect(stillFailing(failed, [w('s0', 'library.scan', 'succeeded', '2026-11-29T09:00:00Z')])).toHaveLength(1)
    expect(stillFailing(failed, [w('s1', 'library.scan', 'succeeded', '2026-11-29T11:00:00Z', 'lib_b')])).toHaveLength(1)
  })
})
