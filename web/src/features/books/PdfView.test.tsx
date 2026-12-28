// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { createRef } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { t } from '../../i18n'
import { loadBooksText } from '../../i18n/dict'
import { FRAME_WAIT } from './EpubView'
import { usual } from './look'
import { PdfView } from './PdfView'
import type { ViewHandle, ViewProps } from './view'

vi.mock('./pdfjs', () => ({ pdfLibrary: { library: '/lib', worker: '/worker' }, pdfAid: (n: string) => (n === 'known.bcmap' ? '/aid' : undefined) }))

const SIZE = 5 << 20
const heard = { onShown: vi.fn(), onEnd: vi.fn(), onTap: vi.fn(), onKey: vi.fn(), onLink: vi.fn(), onExternal: vi.fn(), onBright: vi.fn(), onZoom: vi.fn(), onOpened: vi.fn() }
const ref = createRef<ViewHandle>()
const props = { ref, book: { id: 'bok_1', title: 'Atlas', cover_url: '/c', can_edit: true }, file: { id: 'fil_1', size_bytes: SIZE }, content: {}, look: { ...usual }, notes: [], start: { place: 4 }, auto: 0, ...heard } as unknown as ViewProps & typeof heard
const asked: [string, string | undefined][] = []

type Told = { type: string; [k: string]: unknown }
function greet() {
  const w = document.querySelector('iframe')!.contentWindow!
  const told: Told[] = []
  let port: { onmessage: ((m: { data: unknown }) => void) | null } | undefined
  vi.stubGlobal('MessageChannel', class {
    port1 = { onmessage: null as ((m: { data: unknown }) => void) | null, postMessage: (m: Told) => told.push(m), close: () => {} }
    port2 = {}
    constructor() {
      port = this.port1
    }
  })
  vi.spyOn(w, 'postMessage').mockImplementation(() => {})
  act(() => void window.dispatchEvent(new MessageEvent('message', { data: { type: 'pf-frame' }, source: w })))
  return { told, last: (type: string) => told.filter((m) => m.type === type).at(-1), say: (m: Told) => act(async () => (port!.onmessage!({ data: m }), await vi.advanceTimersByTimeAsync(0))) }
}

beforeEach(async () => {
  await loadBooksText()
  vi.useFakeTimers()
  asked.length = 0
  vi.stubGlobal('fetch', (url: string, o?: { headers?: { Range?: string } }) => {
    const range = o?.headers?.Range
    asked.push([url, range])
    const [a, b] = range?.match(/\d+/g)?.map(Number) ?? [0, 9]
    return Promise.resolve({ ok: true, status: range ? 206 : 200, arrayBuffer: () => Promise.resolve(new ArrayBuffer(b - a + 1)) })
  })
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  Object.values(heard).forEach((f) => f.mockClear())
})

it('hands over the library and the file piece by piece, and nothing it does not know', async () => {
  render(<PdfView {...props} />)
  const f = greet()
  await f.say({ type: 'ready' })
  expect(f.last('open')).toMatchObject({ at: 4, length: SIZE })
  await f.say({ type: 'want', begin: 1000, end: 3000 })
  expect(asked.at(-1)![1]).toBe('bytes=1000-2999')
  expect((f.last('piece')!.data as ArrayBuffer).byteLength).toBe(2000)
  const before = asked.length
  await f.say({ type: 'aid', name: '../../api/v1/me' })
  expect(f.last('aid')).toMatchObject({ data: null })
  expect(asked).toHaveLength(before)
  await f.say({ type: 'aid', name: 'known.bcmap' })
  expect(asked.at(-1)![0]).toBe('/aid')
  await f.say({ type: 'want', begin: SIZE + 5, end: SIZE + 900 })
  expect(screen.getByText(t.books.reader.pdfFailed)).toBeTruthy()
})

it('checks what the frame says before it becomes a place', async () => {
  render(<PdfView {...props} />)
  const f = greet()
  await f.say({ type: 'opened', pages: 10 })
  await f.say({ type: 'place', first: 2, last: 3 })
  expect(heard.onShown).toHaveBeenLastCalledWith(expect.objectContaining({ place: 2, through: 3, end: false, percent: 2 / 9 }))
  await f.say({ type: 'place', first: 8, last: 9 })
  expect(heard.onShown).toHaveBeenLastCalledWith(expect.objectContaining({ place: 8, end: true, percent: 1 }))
  await f.say({ type: 'place', first: 9e9, last: -4 })
  expect(heard.onShown).toHaveBeenLastCalledWith(expect.objectContaining({ place: 9, through: 9 }))
  await f.say({ type: 'toc', toc: [{ title: 'Un', chapter: 99, children: [{ title: 5, chapter: 3 }] }, null] })
  expect(heard.onOpened.mock.lastCall![0].toc).toMatchObject([{ title: 'Un', chapter: -1, children: [{ title: '', chapter: 3 }] }, { title: '', chapter: -1 }])
  await f.say({ type: 'zoom', zoom: 900 })
  expect(heard.onZoom).not.toHaveBeenCalled()
  await f.say({ type: 'zoom', whole: true })
  expect(heard.onZoom).toHaveBeenCalledWith('page')
})

it('asks for the password, waits for it, and says when it is not the one', async () => {
  render(<PdfView {...props} />)
  const f = greet()
  await f.say({ type: 'ready' })
  await f.say({ type: 'password', wrong: false })
  await act(() => vi.advanceTimersByTimeAsync(FRAME_WAIT * 3))
  const field = screen.getByLabelText(t.books.reader.password.label)
  fireEvent.change(field, { target: { value: 'ouvre' } })
  fireEvent.submit(field.closest('form')!)
  expect(f.last('password')).toMatchObject({ value: 'ouvre' })
  await f.say({ type: 'password', wrong: true })
  expect(screen.getByRole('alert').textContent).toBe(t.books.reader.password.wrong)
})

it('answers the last search only', async () => {
  render(<PdfView {...props} />)
  const f = greet()
  await f.say({ type: 'opened', pages: 10 })
  const stop = new AbortController()
  const first = ref.current!.search('un', stop.signal)
  stop.abort(new Error('gone'))
  await expect(first).rejects.toThrow('gone')
  const second = ref.current!.search('deux', new AbortController().signal)
  const id = f.last('search')!.id as number
  await f.say({ type: 'hits', id: id - 1, hits: [], more: false })
  await f.say({ type: 'hits', id, hits: [{ chapter: 3, offset: 2, length: 4, match: 'deux' }, { chapter: 77, length: 1 }], more: false })
  expect((await second).hits).toMatchObject([{ chapter: 3, match: 'deux' }])
})
