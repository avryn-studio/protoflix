// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import { resetStore } from '../../api/store'
import { loadConsoleText } from '../../i18n/dict'
import type { ServerTitleDetail } from '../../lib/library'
import type { TranslationItem, Translations } from '../../lib/subtitleTranslation'

const calls: { path: string; method: string; body?: unknown }[] = []
let now: Translations
let role = 'admin'

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: unknown } = {}) => {
    calls.push({ path, method: init.method ?? 'GET', body: init.body })
    return Promise.resolve(now)
  },
}))
vi.mock('../../lib/serverSession', () => ({ useServerSession: () => ({ state: 'signed_in', me: { role } }) }))

const { SubtitleTranslation } = await import('./SubtitleTranslation')

const setup = { ready: true, provider: 'claude', model: 'claude-opus-5-5', host: 'api.anthropic.com', home: false, destination: 'd1', price_date: '2026-12-13' } as const
const item = (job?: Partial<TranslationItem['job']>): TranslationItem =>
  ({
    item_id: 'itm_1',
    title: 'Film',
    sources: [{ kind: 'burned' }, { kind: 'text', track_id: 's3', language: 'eng' }],
    tracks: [],
    job: job && { source: 'burned', language: 'fre', lines: 0, done: 0, estimate: { input: 0, output: 0 }, used: { input: 0, output: 0 }, updated_at: '', ...job },
  }) as TranslationItem
const film = { id: 'itm_1', server: { episodes: {}, versions: [] } } as unknown as ServerTitleDetail

beforeAll(() => loadConsoleText())
beforeEach(() => {
  calls.length = 0
  role = 'admin'
  resetStore()
})
afterEach(cleanup)

it('looks for the lines first, and sends nothing without a yes to the cost', async () => {
  now = { setup, items: [item()] }
  const view = render(<SubtitleTranslation t={film} />)
  fireEvent.click(await view.findByRole('button', { name: /Repérer/ }))
  await waitFor(() => expect(calls.at(-1)).toMatchObject({ method: 'POST', body: { source: 'burned', language: 'fr' } }))
  cleanup()

  resetStore()
  now = { setup, items: [item({ status: 'ready', lines: 124, estimate_usd: 0.42 })] }
  const next = render(<SubtitleTranslation t={film} />)
  await next.findByText(/124 répliques repérées/)
  expect(next.getByText(/124 images du bas de l’écran.*api\.anthropic\.com/)).toBeTruthy()
  fireEvent.click(next.getByRole('button', { name: /Traduire pour environ 0,42/ }))
  await waitFor(() => expect(calls.at(-1)).toMatchObject({ method: 'POST', path: '/api/v1/items/itm_1/subtitles/translations/start', body: { destination: 'd1' } }))
})

it('asks for the very track chosen', async () => {
  now = { setup, items: [item()] }
  const view = render(<SubtitleTranslation t={film} />)
  fireEvent.change(await view.findByLabelText('À traduire'), { target: { value: 'track:s3' } })
  fireEvent.click(view.getByRole('button', { name: /Repérer/ }))
  await waitFor(() => expect(calls.at(-1)?.body).toEqual({ source: 'track', track_id: 's3', language: 'fr' }))
})

it('stays out of sight while it is off, and for anyone but an administrator', async () => {
  now = { setup: { ...setup, ready: false }, items: [item()] }
  const view = render(<SubtitleTranslation t={film} />)
  await waitFor(() => expect(calls).toHaveLength(1))
  expect(view.container.textContent).toBe('')
  cleanup()
  role = 'member'
  render(<SubtitleTranslation t={film} />)
  expect(calls).toHaveLength(1)
})
