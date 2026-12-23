// @vitest-environment jsdom
import { act, cleanup, render } from '@testing-library/react'
import { createRef } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { getTitle } from '../../data/titles'
import { resolve } from './playback'
import { Player } from './PlayerView'
import type { ServerEngine } from './PlayerView'

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', async () => new Response('{}', { status: 404, headers: { 'Content-Type': 'application/json' } }))
  for (const m of ['play', 'pause', 'load'] as const) vi.spyOn(HTMLMediaElement.prototype, m).mockImplementation((() => Promise.resolve()) as never)
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

/** The player 3 s before the length the server gives. */
function ending(ended: boolean) {
  const t = getTitle('m_dune2')!
  const now = resolve(t)
  const nothing = () => {}
  const engine = {
    video: createRef<HTMLVideoElement>(), session: null, serverBehind: 0, lowered: 0, position: now.duration - 3, positionNow: () => now.duration - 3, heading: () => now.duration - 3, playing: !ended, ended,
    outside: { n: 0, play: true }, waiting: false, buffered: 0, seekingTo: null, error: null, cues: [], play: nothing, pause: nothing, seek: nothing, restart: nothing, retry: nothing,
    setSubtitle: nothing, burnSubtitle: async () => ({ ok: true }) as const, burnt: null, adapted: null,
  } satisfies ServerEngine
  const r = render(
    <MemoryRouter>
      <Player t={t} now={now} engine={engine} />
    </MemoryRouter>,
  )
  act(() => void vi.advanceTimersByTime(3_000))
  return r.container.querySelector('[data-ended]')
}

it('shows the end when the stream ended, before the length the server gives', () => {
  expect(ending(true)).not.toBeNull()
})

it('does not while it still plays', () => {
  expect(ending(false)).toBeNull()
})
