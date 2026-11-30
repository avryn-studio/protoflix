// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { reportText, toAsk } from './errorReports'
import type { ErrorReport, PendingReports } from './errorReports'

const report = (fp: string): ErrorReport => ({
  schema: 1,
  fingerprint: fp,
  software: { version: '0.9.3', os: 'linux', arch: 'arm64' },
  level: 'ERROR',
  message: 'conversion failed',
  count: 2,
  first_day: '2026-11-28',
  last_day: '2026-11-28',
})

const pending = (mode: PendingReports['mode'], ids: string[]): PendingReports => ({
  mode,
  sending: 'copy',
  reception: 'protoflix.club',
  sending_enabled: false,
  pending: ids.map((id) => ({ id, message: 'conversion failed', count: 2, last_seen: '2026-11-28T10:00:00Z', report: report(id) })),
})

describe('error reports', () => {
  it('asks about the pending errors not put off, and only in ask mode', () => {
    expect(toAsk(pending('ask', ['a', 'b']), new Set(['a'])).map((p) => p.id)).toEqual(['b'])
    expect(toAsk(pending('never', ['a']), new Set())).toEqual([])
    expect(toAsk(undefined, new Set())).toEqual([])
  })

  it('copies exactly what the server built', () => {
    const one = reportText([report('a')])
    expect(JSON.parse(one)).toEqual(report('a'))
    expect(JSON.parse(reportText([report('a'), report('b')]))).toHaveLength(2)
  })
})

describe('« Plus tard »', () => {
  it('holds a day on this device, then the error is asked again', async () => {
    const { putOff, putOffNow, LATER_FOR } = await import('./errorReports')
    localStorage.clear()
    putOff(['a'], 1000)
    expect([...putOffNow(1000 + LATER_FOR - 1)]).toEqual(['a'])
    expect([...putOffNow(1000 + LATER_FOR + 1)]).toEqual([])
  })
})
