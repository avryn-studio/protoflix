// @vitest-environment jsdom
import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { createMemoryRouter, RouterProvider, useSearchParams } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import { resetStore } from '../../api/store'
import { loadBooksText } from '../../i18n/dict'

const original = { id: 'fil_1', format: 'epub', state: 'ready', problem: '' }
const translation = { id: 'fil_t', format: 'epub', state: 'ready', problem: 'translation' }
let files = [original, translation]

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string) =>
    Promise.resolve(path.endsWith('/translations') ? { items: [{ id: 'fil_t', file_id: 'fil_1', language: 'fre', status: 'done' }] } : { id: 'bok_1', title: 'The Sea', files }),
}))
vi.mock('./ReaderPage', () => ({
  ReaderPage: ({ language }: { language?: string }) => <main lang={language}>reading {useSearchParams()[0].get('fichier') ?? 'first'}</main>,
}))

const { BookReader } = await import('./BookReader')
const open = () => render(<RouterProvider router={createMemoryRouter([{ path: '/livres/:id/lire', element: <BookReader /> }], { initialEntries: ['/livres/bok_1/lire'] })} />)

beforeAll(() => loadBooksText())
beforeEach(() => {
  files = [original, translation]
  resetStore()
})
afterEach(() => {
  vi.useRealTimers()
  cleanup()
})

it('goes from the original to its translation, once the first is closed', async () => {
  const view = open()
  const pick = (await view.findByRole('combobox')) as HTMLSelectElement
  expect([...pick.options].map((o) => o.text)).toEqual(['Original', 'Français'])
  expect(pick.value).toBe('fil_1')
  expect(view.getByRole('main').lang).toBe('')
  vi.useFakeTimers()
  fireEvent.change(pick, { target: { value: 'fil_t' } })
  // Closed first, so that its place is written before the other opens.
  expect(view.queryByRole('main')).toBeNull()
  await act(() => vi.advanceTimersByTimeAsync(500))
  expect(view.getByRole('main').textContent).toBe('reading fil_t')
  // The voices of the device are chosen by it.
  expect(view.getByRole('main').lang).toBe('fr')
})

it('offers nothing for a book without a translation', async () => {
  files = [original]
  const view = open()
  await view.findByRole('main')
  await act(() => new Promise((r) => setTimeout(r, 50)))
  expect(view.queryByRole('combobox')).toBeNull()
})
