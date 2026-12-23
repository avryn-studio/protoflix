// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { t } from '../../i18n'
import { loadBooksText } from '../../i18n/dict'
import { EpubView, FRAME_WAIT } from './EpubView'
import type { ViewProps } from './view'

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: () => Promise.resolve({ html: '<p>x</p>', styles: [], resources: [], length: 1 }),
}))
vi.mock('./look', async (real) => ({ ...(await real<typeof import('./look')>()), frameSettings: () => ({ settings: {}, frame: 600 }) }))

const nothing = () => {}
const props = {
  book: { id: 'bok_1', title: 'Verne', language: 'fr' },
  file: { id: 'fil_1' },
  content: { lengths: [1], rtl: false, fixed: false },
  look: {},
  notes: [],
  start: { place: 0, offset: 0 },
  onShown: nothing,
  onEnd: nothing,
  onTap: nothing,
  onKey: nothing,
  onLink: nothing,
  onExternal: nothing,
  onSelect: nothing,
  onMark: nothing,
  onFootnote: nothing,
  onPicture: nothing,
  onBright: nothing,
  auto: 0,
} as unknown as ViewProps

/** The frame's end of the port, once it has said it is there; `told` is what it was told. */
function greet() {
  const w = document.querySelector('iframe')!.contentWindow!
  const told: { type: string }[] = []
  let port: { onmessage: ((m: { data: unknown }) => void) | null } | undefined
  class Channel {
    port1 = { onmessage: null as ((m: { data: unknown }) => void) | null, postMessage: (m: { type: string }) => told.push(m), close: nothing }
    port2 = {}
    constructor() {
      port = this.port1
    }
  }
  vi.stubGlobal('MessageChannel', Channel)
  vi.spyOn(w, 'postMessage').mockImplementation(nothing)
  act(() => void window.dispatchEvent(new MessageEvent('message', { data: { type: 'pf-frame' }, source: w })))
  return { told, say: (type: string) => act(() => port!.onmessage!({ data: { type } })) }
}
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

beforeEach(async () => {
  await loadBooksText()
  vi.useFakeTimers()
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(800)
  vi.stubGlobal('ResizeObserver', class {
    observe = nothing
    disconnect = nothing
  })
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('says so when the frame never comes up, and makes another one (audit 2026-12)', async () => {
  render(<EpubView {...props} />)
  const first = document.querySelector('iframe')
  await pass(FRAME_WAIT - 1)
  expect(screen.queryByRole('alert')).toBeNull()
  await pass(1)
  fireEvent.click(screen.getByRole('button', { name: t.books.retry }))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(document.querySelector('iframe')).not.toBe(first)
})

it('says so when a chapter is never laid out, and asks for it again', async () => {
  render(<EpubView {...props} />)
  const frame = greet()
  frame.say('ready')
  await pass(0)
  expect(frame.told.filter((m) => m.type === 'show')).toHaveLength(1)
  frame.say('failed')
  fireEvent.click(screen.getByRole('button', { name: t.books.retry }))
  await pass(0)
  expect(frame.told.filter((m) => m.type === 'show')).toHaveLength(2)
  frame.say('shown')
  await pass(2 * FRAME_WAIT)
  expect(screen.queryByRole('alert')).toBeNull()
})
