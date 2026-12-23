// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'

const calls: { method: string; path: string; body?: unknown }[] = []
let answer: (method: string, path: string) => unknown = () => ({ items: [] })

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: async (path: string, init: { method?: string; body?: unknown } = {}) => {
    calls.push({ method: init.method ?? 'GET', path, body: init.body })
    return answer(init.method ?? 'GET', path)
  },
}))

const { AdviseTitle } = await import('./AdviseTitle')
const { Advised } = await import('../home/Advised')
const { resetStore } = await import('../../api/store')

const people = [
  { id: 'acc_1', display_name: 'Ana', color: '#112233' },
  { id: 'acc_2', display_name: 'Zoé', color: '#445566' },
]

beforeEach(() => {
  calls.length = 0
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver
})
afterEach(() => {
  cleanup()
  resetStore()
})

describe('advising a title', () => {
  it('offers nothing without anyone to send it to', async () => {
    answer = () => ({ items: [] })
    const view = render(<AdviseTitle id="itm_1" name="Heat" />)
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0].path).toBe('/api/v1/me/advice/people?item_id=itm_1')
    expect(view.queryByRole('button')).toBeNull()
  })

  it('sends to the person picked, with the note, and says why when it is refused', async () => {
    let refuse = true
    answer = (method) => {
      if (method === 'GET') return { items: people }
      if (refuse) throw new ApiError(429, 'rate_limited', '')
      return undefined
    }
    const view = render(<AdviseTitle id="itm_2" name="Heat" />)
    fireEvent.click(await view.findByRole('button', { name: 'Conseiller à un proche' }))
    const send = view.getByRole('button', { name: 'Envoyer' }) as HTMLButtonElement
    expect(send.disabled).toBe(true) // nobody picked yet
    fireEvent.click(view.getByRole('radio', { name: 'Zoé' }))
    fireEvent.change(view.getByRole('textbox'), { target: { value: 'À voir' } })
    fireEvent.click(send)
    expect((await view.findByRole('alert')).textContent).toContain('30 conseils')
    refuse = false
    fireEvent.click(send)
    await waitFor(() => expect(view.queryByRole('dialog')).toBeNull())
    expect(calls.at(-1)).toEqual({ method: 'POST', path: '/api/v1/me/advice', body: { item_id: 'itm_2', to: 'acc_2', note: 'À voir' } })
  })
})

describe('titles advised, on the home', () => {
  const item = { id: 'itm_3', kind: 'movie', title: 'Heat', availability: 'available' }
  const home = () =>
    render(
      <MemoryRouter>
        <Advised />
      </MemoryRouter>,
    )

  it('shows who and their note, and goes once dismissed', async () => {
    let list = [{ id: 'adv_1', item, from: people[0], note: 'Pour ce soir', sent_at: '2026-12-21T10:00:00Z' }]
    answer = (method) => {
      if (method === 'DELETE') return void (list = [])
      return { items: list }
    }
    const view = home()
    expect((await view.findByRole('link', { name: 'Heat, conseillé par Ana' })).getAttribute('href')).toContain('itm_3')
    expect(view.getByText('Pour ce soir')).toBeTruthy()
    fireEvent.click(view.getByRole('button', { name: 'Écarter « Heat »' }))
    await waitFor(() => expect(view.queryByRole('heading')).toBeNull())
    expect(calls.some((c) => c.method === 'DELETE' && c.path === '/api/v1/me/advice/adv_1')).toBe(true)
  })

  it('takes no room without advice', async () => {
    answer = () => ({ items: [] })
    const view = home()
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(view.container.innerHTML).toBe('')
  })
})
