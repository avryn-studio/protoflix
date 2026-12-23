import { describe, expect, it } from 'vitest'
import { formatRecoveryKey, lastGroupMatches, newRecoveryKey } from './recoveryKey'

describe('the recovery key of the backups (ADR 0070)', () => {
  it('is written as the server reads it', () => {
    // The same key as vectorKey, in server/internal/backup/seal_test.go.
    expect(formatRecoveryKey(Uint8Array.from({ length: 20 }, (_, i) => i))).toBe('PFR1-000G-40R4-0M30-E209-185G-R38E-1W81-24GK-VZX4')
  })
  it('is new each time', () => {
    const a = newRecoveryKey()
    expect(a).toMatch(/^PFR1(-[0-9A-HJKMNP-TV-Z]{4}){9}$/)
    expect(newRecoveryKey()).not.toBe(a)
  })
  it('takes its last group as a person types it', () => {
    expect(lastGroupMatches('PFR1-0000-01X4', ' o1x4 ')).toBe(true)
    expect(lastGroupMatches('PFR1-0000-01X4', 'olx4')).toBe(true)
    expect(lastGroupMatches('PFR1-0000-01X4', '01X5')).toBe(false)
    expect(lastGroupMatches('PFR1-0000-01X4', '')).toBe(false)
  })
})
