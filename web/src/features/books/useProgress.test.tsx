// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import { dismissToast, useToast } from '../../design/primitives/toast'
import { loadBooksText } from '../../i18n/dict'
import { ApiError } from '../../lib/api'
import type { Book, BookFile } from './data'
import { useProgress } from './useProgress'
import type { Shown } from './view'

type Stored = { file_id: string; place: number; offset: number; percent: number; finished: boolean; updated_at: string }
const day = (n: number) => `2026-12-25T10:00:0${n}Z`
const further: Stored = { file_id: 'fil_1', place: 7, offset: 40, percent: 0.7, finished: false, updated_at: day(5) }
const calls: { path: string; body: unknown }[] = []
let answer: () => Promise<unknown>

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, o?: { body?: unknown }) => {
    if (!path.includes('/progress')) return Promise.resolve({ progress: further })
    calls.push({ path, body: o?.body })
    return answer()
  },
}))

const book = { id: 'bok_1', progress: { ...further, place: 1, percent: 0.1, updated_at: day(1) } } as unknown as Book
const file = { id: 'fil_1' } as BookFile
const shown = (offset: number): Shown => ({ place: 1, offset, until: offset + 10, percent: 0.1, page: 0, pages: 9, end: false, text: '' })
const known = () => calls.map((c) => new URLSearchParams(c.path.split('?')[1]).get('known'))
const go = vi.fn()
const start = (b = book) => renderHook(() => ({ ...useProgress(b, file, go), toast: useToast() }))
const turn = async (r: ReturnType<typeof start>, offset: number) => {
  act(() => r.result.current.keep(shown(offset)))
  await act(() => vi.advanceTimersByTimeAsync(1300))
}

beforeAll(() => loadBooksText())
beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response())))
  calls.length = 0
  go.mockClear()
  answer = () => Promise.resolve({ ...further, updated_at: day(2) })
})
afterEach(() => {
  cleanup()
  dismissToast()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('says the last place it knew of with each one it keeps', async () => {
  const r = start()
  await turn(r, 0)
  expect(calls).toEqual([]) // opening moves nothing
  await turn(r, 10)
  await turn(r, 20)
  expect(known()).toEqual([day(1), day(2)])
})

it('says it knew of none for a book never opened', async () => {
  const r = start({ id: 'bok_1' } as Book)
  await turn(r, 0)
  await turn(r, 10)
  expect(known()).toEqual(['none'])
})

it('waits for the answer before the next place, so that it never argues with itself', async () => {
  let done: (v: unknown) => void = () => {}
  answer = () => new Promise((ok) => (done = ok))
  const r = start()
  await turn(r, 0)
  await turn(r, 20)
  await turn(r, 10)
  expect(calls).toHaveLength(1)
  done({ ...further, updated_at: day(3) })
  await act(() => vi.advanceTimersByTimeAsync(400))
  expect(known()).toEqual([day(1), day(3)])
})

it('offers the place read further elsewhere, and reading on stays here', async () => {
  answer = () => Promise.reject(new ApiError(409, 'book_further', '', 0, {}, '', { progress: further }))
  const r = start()
  await turn(r, 0)
  await turn(r, 10)
  expect(r.result.current.toast?.text).toContain('70')
  r.result.current.toast?.action?.run()
  expect(go).toHaveBeenCalledWith(further)
  answer = () => Promise.resolve({ ...further, updated_at: day(6) })
  await turn(r, 20)
  expect(known()).toEqual([day(1), day(5)])
})

it('offers it on coming back to a tab left open', async () => {
  const r = start()
  await turn(r, 0)
  await act(async () => {
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(10)
  })
  expect(r.result.current.toast?.action).toBeTruthy()
  expect(calls).toEqual([])
})
