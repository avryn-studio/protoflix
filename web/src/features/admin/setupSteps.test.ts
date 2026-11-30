// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import { firstSteps, keepSteps, keptSteps, stepsLeft } from './setupSteps'
import type { SetupFacts } from './setupSteps'

const fresh: SetupFacts = { libraries: 0, tmdb: 'disabled', clients: ['protoflix-web'], accounts: 1, invitations: 0 }
const state = (f: SetupFacts, skipped: Parameters<typeof firstSteps>[1] = []) =>
  Object.fromEntries(firstSteps(f, skipped).map((s) => [s.id, s.done ? 'done' : s.skipped ? 'skipped' : 'open']))

describe('the administrator’s first steps', () => {
  it('on a server just installed: only the account is done', () => {
    expect(state(fresh)).toEqual({ account: 'done', library: 'open', metadata: 'open', device: 'open', people: 'open' })
    expect(stepsLeft(firstSteps(fresh))).toBe(4)
  })

  it('each step is done by what the server reports', () => {
    const all = state({ libraries: 2, tmdb: 'enabled', clients: ['protoflix-web', 'protoflix-android-tv'], accounts: 1, invitations: 1 })
    expect(Object.values(all).every((s) => s === 'done')).toBe(true)
  })

  it('a web browser alone is not a TV or a phone; another account counts as much as an invitation', () => {
    const s = state({ ...fresh, clients: ['protoflix-web', 'protoflix-web'], accounts: 2 })
    expect(s.device).toBe('open')
    expect(s.people).toBe('done')
  })

  it('TMDB set up but in error is not done', () => {
    expect(state({ ...fresh, tmdb: 'error' }).metadata).toBe('open')
  })

  it('sets aside only the optional steps, and done wins over set aside', () => {
    const s = state({ ...fresh, accounts: 3 }, ['library', 'metadata', 'people'])
    expect(s.library).toBe('open')
    expect(s.metadata).toBe('skipped')
    expect(s.people).toBe('done')
  })

  it('leads each step to where it is done', () => {
    const steps = firstSteps(fresh)
    expect(steps.find((s) => s.id === 'metadata')?.to).toBe('/admin/bibliotheques#sources-metadonnees')
    expect(steps.find((s) => s.id === 'device')?.alt).toBe('/compte#telephone')
  })
})

describe('what this browser remembers', () => {
  beforeEach(() => localStorage.clear())

  it('per account, merged', () => {
    keepSteps('acc_a', { skipped: ['metadata'] })
    keepSteps('acc_a', { quiet: true })
    keepSteps('acc_b', { hidden: true })
    expect(keptSteps('acc_a')).toEqual({ skipped: ['metadata'], quiet: true })
    expect(keptSteps('acc_b')).toEqual({ hidden: true })
    expect(keptSteps('acc_c')).toEqual({})
  })
})
