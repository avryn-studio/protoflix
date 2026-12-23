// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import { resetStore } from '../../api/store'
import { loadBooksText } from '../../i18n/dict'
import type { Book } from './data'
import type { Translation, Translations as View } from './translated'

const calls: { path: string; method: string; body?: unknown }[] = []
let now: View
let role = 'admin'

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: unknown } = {}) => {
    calls.push({ path, method: init.method ?? 'GET', body: init.body })
    return Promise.resolve(now)
  },
}))
vi.mock('../../lib/serverSession', () => ({ useServerSession: () => ({ state: 'signed_in', me: { role } }) }))

const { Translations } = await import('./Translations')

const setup = { ready: true, provider: 'claude', model: 'claude-opus-5-6', host: 'api.anthropic.com', home: false, destination: 'd1', price_date: '2026-12-23' } as const
const row = (status: Translation['status'], detail: Partial<NonNullable<Translation['detail']>> = {}): Translation => ({
  id: 'fil_t',
  file_id: 'fil_1',
  language: 'fre',
  status,
  detail: { passages: 120, translated: 0, kept: 0, letters: 90000, pictures: false, estimate: { input: 60000, output: 40000 }, used: { input: 0, output: 0 }, updated_at: '', ...detail },
})
const book = { id: 'bok_1', title: 'The Sea', language: 'eng', files: [{ id: 'fil_1', format: 'epub', state: 'ready', problem: '' }] } as unknown as Book

beforeAll(() => loadBooksText())
beforeEach(() => {
  calls.length = 0
  role = 'admin'
  resetStore()
})
afterEach(cleanup)

it('says the cost and where the text goes, and starts nothing without a yes', async () => {
  now = { setup, items: [] }
  const view = render(<Translations book={book} />)
  const look = await view.findByRole('button', { name: /Estimer/ })
  now = { setup, items: [row('ready', { estimate_usd: 1.04 })] }
  fireEvent.click(look)
  const dialog = await view.findByRole('dialog')
  expect(calls.find((c) => c.method === 'POST')).toMatchObject({ path: '/api/v1/books/bok_1/translations', body: { file_id: 'fil_1', language: 'fre', pictures: false } })
  expect(dialog.textContent).toMatch(/tout le texte du livre.*api\.anthropic\.com \(claude-opus-5-6\)/)
  expect(dialog.textContent).toMatch(/120 passages à traduire/)
  expect(document.activeElement?.textContent).toBe('Annuler') // a stray Enter spends nothing
  expect(calls.some((c) => c.path.endsWith('/start'))).toBe(false)
  now = { setup, items: [row('translating')] }
  fireEvent.click(view.getByRole('button', { name: /Traduire pour environ 1,04/ }))
  await waitFor(() => expect(calls.at(-1)).toMatchObject({ path: '/api/v1/books/bok_1/translations/fil_t/start', body: { destination: 'd1' } }))
  await waitFor(() => expect(view.queryByRole('dialog')).toBeNull())
})

it('says that nothing leaves with an AI at home', async () => {
  const home = { ...setup, provider: 'compatible', model: 'gemma', host: '192.168.1.20', home: true } as const
  now = { setup: home, items: [row('stopped', { translated: 40 })] }
  const view = render(<Translations book={book} />)
  await view.findByText(/40 passages sur 120 sont traduits/)
  now = { setup: home, items: [row('ready', { translated: 40, estimate_usd: 0 })] }
  fireEvent.click(view.getByRole('button', { name: 'Reprendre' }))
  const dialog = await view.findByRole('dialog')
  expect(dialog.textContent).toMatch(/rien ne quitte la maison/)
  expect(dialog.textContent).toMatch(/80 passages à traduire, 40 déjà traduits/)
  expect(dialog.textContent).not.toMatch(/\$/)
})

it('has the pages of a scan looked at, to translate or only to write out', async () => {
  const scan = { ...book, files: [{ id: 'fil_1', format: 'pdf', state: 'ready', problem: '' }] } as unknown as Book
  now = { setup, items: [] }
  const view = render(<Translations book={scan} />)
  expect(view.queryByRole('option', { name: /sans traduire/ })).toBeNull()
  fireEvent.change(await view.findByLabelText('Lecture du PDF'), { target: { value: 'pictures' } })
  fireEvent.change(view.getByLabelText('Traduire en'), { target: { value: 'und' } })
  now = { setup, items: [{ ...row('ready', { passages: 0, pictures: true, pages: 36, pages_read: 4, estimate_usd: 0.6 }), language: 'und' }] }
  fireEvent.click(view.getByRole('button', { name: /Estimer/ }))
  const dialog = await view.findByRole('dialog')
  expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ file_id: 'fil_1', language: 'und', pictures: true })
  expect(dialog.textContent).toMatch(/Transcrire « The Sea » \?/)
  expect(dialog.textContent).toMatch(/image de chaque page scannée part vers api\.anthropic\.com/)
  expect(dialog.textContent).toMatch(/32 pages à regarder, 4 déjà lues/)
  now = { setup, items: [{ ...row('translating', { passages: 0, pictures: true, pages: 36, pages_read: 9 }), language: 'und' }] }
  fireEvent.click(view.getByRole('button', { name: 'Transcrire' }))
  await view.findByText(/Lecture des pages : 9 sur 36/)
  expect(view.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('25')
})

it('warns when the text of a scan was put there by a machine', async () => {
  now = { setup, items: [row('ready', { scan: true, estimate_usd: 0.4 })] }
  const view = render(<Translations book={book} />)
  now = { setup, items: [row('ready', { scan: true, estimate_usd: 0.4 })] }
  fireEvent.click(await view.findByRole('button', { name: /Voir l’estimation/ }))
  expect((await view.findByRole('dialog')).textContent).toMatch(/abîmé sous les tampons/)
})

it('says why one stopped, and stops or removes one', async () => {
  now = { setup, items: [row('failed', { translated: 12, code: 'ai_no_credit' })] }
  const view = render(<Translations book={book} />)
  await view.findByText(/n’a plus de crédit/)
  fireEvent.click(view.getByRole('button', { name: /Supprimer la traduction/ }))
  await view.findByRole('dialog')
  expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
  fireEvent.click(view.getByRole('button', { name: 'Supprimer' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.path.endsWith('/translations/fil_t'))).toBe(true))
  cleanup()
  resetStore()
  now = { setup, items: [row('translating', { translated: 30 })] }
  const next = render(<Translations book={book} />)
  expect((await next.findByRole('progressbar')).getAttribute('aria-valuenow')).toBe('25')
  fireEvent.click(next.getByRole('button', { name: /Arrêter/ }))
  await waitFor(() => expect(calls.at(-1)?.path).toMatch(/\/stop$/))
})

it('shows nothing to others, nor while the module is off', async () => {
  role = 'adult'
  now = { items: [] }
  const view = render(<Translations book={book} />)
  await Promise.resolve()
  expect(view.container.innerHTML).toBe('')
  expect(calls).toEqual([])
  cleanup()
  role = 'admin'
  now = { setup: { ...setup, ready: false }, items: [] }
  const off = render(<Translations book={book} />)
  await waitFor(() => expect(calls.length).toBe(1))
  expect(off.container.innerHTML).toBe('')
})
