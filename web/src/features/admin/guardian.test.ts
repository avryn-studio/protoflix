import { describe, expect, it } from 'vitest'
import { diskOrder, freeShare, headline, isReadOnly, smartNeedsSetup, smartState } from './guardian'
import type { GuardianDisk, GuardianEvent, GuardianOverview } from './guardian'

const sums = (over: Partial<GuardianOverview['checksums']> = {}): GuardianOverview['checksums'] => ({
  enabled: true,
  rate_mib: 25,
  verify_days: 90,
  files: 10,
  bytes: 1000,
  hashed: 10,
  hashed_bytes: 1000,
  due: 0,
  due_bytes: 0,
  mismatch: 0,
  unreadable: 0,
  pass: { running: false, paused: false, read_bytes: 0 },
  ...over,
})

const alert = (severity: GuardianEvent['severity']): GuardianEvent => ({
  id: 'gev_01JD8XQ3R5V7W9Y1Z3A5C7E9G1',
  kind: severity === 'critical' ? 'corrupted' : 'low_space',
  severity,
  at: '2026-11-08T10:00:00Z',
  acknowledged: false,
})

const overview = (over: Partial<GuardianOverview> = {}): GuardianOverview => ({ checksums: sums(), alerts: [], recent: [], disks: [], ...over })

const disk = (over: Partial<GuardianDisk> = {}): GuardianDisk => ({
  id: 'dsk_01JD8XQ3R5V7W9Y1Z3A5C7E9G1',
  key: 'id:usb-Disk_A',
  kind: 'disk',
  label: 'Disk A',
  state: 'present',
  server_data: false,
  health: { volumes: [{ mount_point: '/mnt/a', free_bytes: 50, total_bytes: 1000 }] },
  sources: ['src_01JD8XQ3R5V7W9Y1Z3A5C7E9G1'],
  redundant: false,
  last_seen_at: '2026-11-08T10:00:00Z',
  loss: { files: 2, bytes: 20, lost: 1, weakened: 0, protected: 1, other_files: 0, other_bytes: 0, lost_bytes: 10 },
  alerts: 0,
  ...over,
})

describe('the guardian band', () => {
  it('says the most urgent thing first', () => {
    expect(headline(overview({ alerts: [alert('warning'), alert('critical'), alert('critical')] }))).toEqual({ kind: 'critical', count: 2 })
    expect(headline(overview({ alerts: [alert('warning')] }))).toEqual({ kind: 'warnings', count: 1 })
  })

  it('tells the first reading from a library verified whole', () => {
    expect(headline(overview({ checksums: sums({ hashed: 4, hashed_bytes: 250 }) }))).toEqual({ kind: 'first_read', share: 0.25, leftBytes: 750 })
    expect(headline(overview())).toEqual({ kind: 'good', files: 10 })
    expect(headline(overview({ checksums: sums({ files: 0, bytes: 0, hashed: 0, hashed_bytes: 0 }) })).kind).toBe('empty')
    expect(headline(overview({ checksums: sums({ enabled: false }) })).kind).toBe('off')
  })
})

describe('a disk card', () => {
  it('shows the fullest volume', () => {
    const d = disk({ health: { volumes: [{ mount_point: '/a', free_bytes: 500, total_bytes: 1000 }, { mount_point: '/b', free_bytes: 10, total_bytes: 100 }, { mount_point: '/c' }] } })
    expect(freeShare(d)).toEqual({ free: 10, total: 100, share: 0.1 })
    expect(freeShare(disk({ health: { volumes: [{ mount_point: '/c' }] } }))).toBeNull()
  })

  it('says SMART as it is, and when it needs the timer', () => {
    expect(smartState(disk())).toBe('not_read')
    expect(smartState(disk({ kind: 'network' }))).toBe('none')
    expect(smartState(disk({ health: { volumes: [], smart: { at: 'x', passed: false } } }))).toBe('failing')
    expect(smartState(disk({ health: { volumes: [], smart: { at: 'x', unavailable: 'Unknown USB bridge' } } }))).toBe('unavailable')
    expect(smartNeedsSetup([disk(), disk({ kind: 'network' })])).toBe(true)
    expect(smartNeedsSetup([disk(), disk({ health: { volumes: [], smart: { at: 'x', passed: true } } })])).toBe(false)
    expect(smartNeedsSetup([disk({ kind: 'volume' })])).toBe(false)
  })

  it('sees a read-only volume', () => {
    expect(isReadOnly(disk())).toBe(false)
    expect(isReadOnly(disk({ health: { volumes: [{ mount_point: '/a', read_only: true }] } }))).toBe(true)
  })

  it('puts absent disks and alerts first', () => {
    const list = [disk({ label: 'B' }), disk({ label: 'A', alerts: 1 }), disk({ label: 'C', state: 'absent' })].sort(diskOrder)
    expect(list.map((d) => d.label)).toEqual(['C', 'A', 'B'])
  })
})
