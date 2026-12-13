import { describe, expect, it } from 'vitest'
import type { DebridHosters } from '../../lib/downloads'
import { hostsOf, isOut, quotaSpent, quotaText, stateText } from './hosts'

type Row = DebridHosters['hosters'][number]
const host = (more: Partial<Row>) =>
  hostsOf({
    provider: 'megadebrid',
    checked_at: null,
    hosters: [{ name: 'Turbobit', domains: ['turbobit.net'], available: true, state: 'announced', served_at: null, refused_at: null, quota: null, used_today: 0, ...more }],
  })![0]

describe('a debrid host', () => {
  it('says the list’s state, and marks what the server saw itself', () => {
    expect(stateText(host({}))).toBe('En ligne')
    expect(stateText(host({ state: 'working', served_at: new Date().toISOString() }))).toMatch(/^En ligne, vérifié /)
    expect(stateText(host({ state: 'refused', refused_at: new Date().toISOString() }))).toMatch(/^Refusé, /)
    expect([host({}), host({ state: 'refused' }), host({ state: 'down' })].map(isOut)).toEqual([false, true, true])
  })
  it('shows its quota, and says when it is not known', () => {
    expect(quotaText(host({}))).toBe('Quota non indiqué')
    expect(quotaText(host({ quota: { unlimited: true, bytes_per_day: null } }))).toBe('Illimité')
    const limited = host({ quota: { unlimited: false, bytes_per_day: 80e9 }, used_today: 80e9 })
    expect(quotaText(limited)).toMatch(/^80.Go \/ 80.Go aujourd’hui$/)
    expect(quotaText(host({ quota: { unlimited: false, bytes_per_day: 80e9 } }))).toMatch(/^0 \/ 80.Go aujourd’hui$/)
    expect(quotaSpent(limited)).toBe(true)
    expect(quotaSpent(host({ used_today: 1 }))).toBe(false)
  })
})
