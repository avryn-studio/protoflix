// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import { firstSteps, keepSteps, keptSteps, stepsLeft } from './setupSteps'
import type { SetupFacts } from './setupSteps'

const fresh: SetupFacts = { libraries: 0, clients: ['protoflix-web'], accounts: 1, invitations: 0 }
const state = (f: SetupFacts, skipped: Parameters<typeof firstSteps>[1] = []) =>
  Object.fromEntries(firstSteps(f, skipped).map((s) => [s.id, s.done ? 'done' : s.skipped ? 'skipped' : 'open']))

describe('the administrator’s first steps', () => {
  it('on a server just installed: only the account is done', () => {
    expect(state(fresh)).toEqual({ account: 'done', library: 'open', device: 'open', people: 'open' })
    expect(stepsLeft(firstSteps(fresh))).toBe(3)
  })

  it('each step is done by what the server reports', () => {
    const all = state({ libraries: 2, clients: ['protoflix-web', 'protoflix-android-tv'], accounts: 1, invitations: 1 })
    expect(Object.values(all).every((s) => s === 'done')).toBe(true)
  })

  it('a web browser alone is not a TV or a phone; another account counts as much as an invitation', () => {
    const s = state({ ...fresh, clients: ['protoflix-web', 'protoflix-web'], accounts: 2 })
    expect(s.device).toBe('open')
    expect(s.people).toBe('done')
  })

  it('sets aside only the optional steps, and done wins over set aside', () => {
    const s = state({ ...fresh, accounts: 3 }, ['library', 'device', 'people'])
    expect(s.library).toBe('open')
    expect(s.device).toBe('skipped')
    expect(s.people).toBe('done')
  })

  it('leads each step to where it is done', () => {
    const steps = firstSteps(fresh)
    expect(steps.find((s) => s.id === 'library')?.to).toBe('/admin/bibliotheques')
    expect(steps.find((s) => s.id === 'device')?.alt).toBe('/compte#telephone')
  })
})

describe('what this browser remembers', () => {
  beforeEach(() => localStorage.clear())

  it('per account, merged', () => {
    keepSteps('acc_a', { skipped: ['device'] })
    keepSteps('acc_a', { quiet: true })
    keepSteps('acc_b', { hidden: true })
    expect(keptSteps('acc_a')).toEqual({ skipped: ['device'], quiet: true })
    expect(keptSteps('acc_b')).toEqual({ hidden: true })
    expect(keptSteps('acc_c')).toEqual({})
  })
})
