import { describe, expect, it } from 'vitest'
import type { ApiJob } from '../../lib/serverAdmin'
import { dropRemovedJobs } from './admin'

const job = (id: string, state: string, type = 'downloads.fetch') => ({ id, state, type }) as ApiJob

describe('dropRemovedJobs', () => {
  const list = [job('a', 'failed'), job('b', 'dead_letter', 'library.scan'), job('c', 'running'), job('d', 'failed', 'library.scan')]

  it('drops the one dismissed', () => {
    expect(dropRemovedJobs(list, { id: 'a' }).map((j) => j.id)).toEqual(['b', 'c', 'd'])
  })

  it('drops every failure of a type', () => {
    expect(dropRemovedJobs(list, { state: 'failed', type: 'library.scan' }).map((j) => j.id)).toEqual(['a', 'c'])
  })

  it('drops every failure', () => {
    expect(dropRemovedJobs(list, { state: 'failed', type: '' }).map((j) => j.id)).toEqual(['c'])
  })

  it('keeps the list when nothing goes', () => {
    expect(dropRemovedJobs(list, { id: 'z' })).toBe(list)
    expect(dropRemovedJobs(list, {})).toBe(list)
  })
})
