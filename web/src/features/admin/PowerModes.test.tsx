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

const est = (n: number, w: number, limits: TranscodeEstimate['limits'] = [], typical = n) => ({
  viewers_4k: n,
  viewers_1080: n * 3,
  viewers_4k_typical: typical,
  viewers_1080_typical: n * 3,
  watts_idle: 2,
  watts_busy: w,
  cpu_share: 0.1,
  limits,
  measured: false,
})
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
  budget_percent: mode === 'eco' ? 70 : 100,
})
const view = (mode: TranscodePolicyView['settings']['mode']): TranscodePolicyView => ({
  settings: settings(mode),
  estimate: est(5, 90),
  modes: [
    { mode: 'eco', settings: settings('eco'), estimate: est(3, 15) },
    { mode: 'balanced', settings: settings('balanced'), estimate: est(4, 75, ['decoder']) },
    { mode: 'max', settings: settings('max'), estimate: est(9, 140, ['decoder', 'cpu'], 14) },
  ],
  chains: [],
  default_order: [],
  hybrid_available: true,
  bench_at: null,
  bench_running: false,
  bench_due: true,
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
    // Max: a range, heavy remux to typical film (the bench measured each chain's cost).
    expect(r.getByText(/9 à 14 lectures 4K HDR|9 to 14 4K HDR playbacks/)).toBeTruthy()
    expect(r.getByText(/^4 lectures 4K HDR|^4 4K HDR playbacks/)).toBeTruthy()
    expect(r.getAllByText(/Limité par|Limited by/).length).toBe(2)
    expect(r.getByText(/estimés|Estimated from/)).toBeTruthy()
    expect(r.getAllByText(/^(Estimé|Estimated)$/)).toHaveLength(3)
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

  it('says, in custom, where sharing stays off because the bench measured it adds nobody', async () => {
    const v = view('custom')
    v.estimate = { ...v.estimate, sharing_no_gain: ['vaapi:/dev/dri/renderD128'] }
    answer = (path) => (path === '/api/v1/admin/transcoding/policy' ? v : {})
    const r = render(<PowerModes />)
    await waitFor(() => expect(r.getByText(/reste éteint sur vaapi|stays off on vaapi/)).toBeTruthy())
  })

  it('says the share of each chip eco uses, and sets it by hand as custom', async () => {
    answer = (path) => (path === '/api/v1/admin/transcoding/policy' ? view('balanced') : {})
    const r = render(<PowerModes />)
    await waitFor(() => expect(r.getByText(/utilisée à 70 %|used at 70 %/)).toBeTruthy())
    fireEvent.change(r.getByRole('combobox'), { target: { value: '80' } })
    await waitFor(() => {
      const sent = calls.find((c) => c.body && (c.body as { budget_percent?: number }).budget_percent === 80)
      expect(sent?.body).toMatchObject({ mode: 'custom', budget_percent: 80 })
    })
  })

  it('measures again, then shows the measured figures and when', async () => {
    let current = view('balanced')
    answer = (path) => {
      if (path === '/api/v1/admin/transcoding/bench') {
        current = { ...current, bench_running: true }
        return { job_id: 'job_1' }
      }
      return path === '/api/v1/admin/transcoding/policy' ? current : {}
    }
    const r = render(<PowerModes />)
    const again = await waitFor(() => r.getByRole('button', { name: /Remesurer|Measure again/ }))
    expect(r.getByText(/nouvelle mesure est prévue|new measurement is planned/)).toBeTruthy()
    fireEvent.click(again)
    await waitFor(() => expect(calls.some((c) => c.path === '/api/v1/admin/transcoding/bench')).toBe(true))
    await waitFor(() => expect((r.getByRole('button', { name: /Mesure en cours|Measuring/ }) as HTMLButtonElement).disabled).toBe(true))

    // Measured: each mode says when.
    cleanup()
    resetStore()
    const measured = (e: TranscodeEstimate) => ({ ...e, measured: true })
    const v = view('balanced')
    current = { ...v, bench_at: '2026-12-06T20:00:00Z', bench_due: false, modes: v.modes.map((m) => ({ ...m, estimate: measured(m.estimate) })) }
    const r2 = render(<PowerModes />)
    await waitFor(() => expect(r2.getAllByText(/^(Mesuré le|Measured on) /)).toHaveLength(3))
  })
})
