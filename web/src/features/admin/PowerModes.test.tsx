// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadConsoleText } from '../../i18n/dict'
import type { TranscodeEstimate, TranscodePolicyView } from '../../api/resources/admin'
import { resetStore } from '../../api/store'

const calls: { path: string; body?: unknown }[] = []
let answer: (path: string, body?: unknown) => unknown = () => ({})

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { body?: unknown } = {}) => {
    calls.push({ path, body: init.body })
    return Promise.resolve(answer(path, init.body))
  },
}))

const { PowerModes } = await import('./PowerModes')

beforeAll(() => loadConsoleText())
afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
  resetStore()
})

const est = (n: number, w: number, limits: TranscodeEstimate['limits'] = []) => ({ viewers_4k: n, viewers_1080: n * 3, watts_idle: 2, watts_busy: w, cpu_share: 0.1, limits, measured: false })
const settings = (mode: TranscodePolicyView['settings']['mode']) => ({
  mode,
  all_cards: mode === 'max',
  disabled: [],
  order: [],
  max_encodes: {},
  reserve: true,
  processor: mode !== 'eco',
  hybrid: mode === 'max',
  release: true,
  release_ahead_minutes: 10,
})
const view = (mode: TranscodePolicyView['settings']['mode']): TranscodePolicyView => ({
  settings: settings(mode),
  estimate: est(5, 90),
  modes: [
    { mode: 'eco', settings: settings('eco'), estimate: est(3, 15) },
    { mode: 'balanced', settings: settings('balanced'), estimate: est(4, 75, ['decoder']) },
    { mode: 'max', settings: settings('max'), estimate: est(9, 140, ['decoder', 'cpu']) },
  ],
  chains: [],
  default_order: [],
  hybrid_available: true,
  bench_at: null,
})

describe('the power modes (ADR 0062)', () => {
  it('shows each mode with what it gives and costs, and switches to one', async () => {
    let current = view('balanced')
    answer = (path, body) => {
      if (path === '/api/v1/admin/transcoding/policy' && body) current = view((body as { mode: 'eco' }).mode)
      return path === '/api/v1/admin/transcoding/policy' ? current : {}
    }
    const r = render(<PowerModes />)
    const radios = await waitFor(() => {
      const all = r.getAllByRole('radio')
      expect(all).toHaveLength(3)
      return all
    })
    expect(radios[1].getAttribute('aria-checked')).toBe('true')
    expect(r.getByText(/9 lectures 4K HDR|9 4K HDR playbacks/)).toBeTruthy()
    expect(r.getAllByText(/Limité par|Limited by/).length).toBe(2)
    expect(r.getByText(/estimés|Estimated/)).toBeTruthy()
    fireEvent.click(radios[0])
    await waitFor(() => expect(calls.some((c) => c.body && (c.body as { mode: string }).mode === 'eco')).toBe(true))
    await waitFor(() => expect(r.getAllByRole('radio')[0].getAttribute('aria-checked')).toBe('true'))
  })

  it('says when the details were set by hand, and turns the release off as custom', async () => {
    answer = (path) => (path === '/api/v1/admin/transcoding/policy' ? view('custom') : {})
    const r = render(<PowerModes />)
    await waitFor(() => expect(r.getByText(/Personnalisé|Custom/)).toBeTruthy())
    expect(r.getAllByRole('radio').every((x) => x.getAttribute('aria-checked') === 'false')).toBe(true)
    const release = r.getAllByRole('switch')[0]
    fireEvent.click(release)
    await waitFor(() => {
      const sent = calls.find((c) => c.body && (c.body as { release?: boolean }).release === false)
      expect(sent?.body).toMatchObject({ mode: 'custom', release: false, release_ahead_minutes: 10 })
    })
  })
})
