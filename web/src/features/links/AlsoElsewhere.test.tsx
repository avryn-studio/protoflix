// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'

const calls: { path: string; method?: string }[] = []
vi.mock('../../lib/api', async (real) => ({
  ...(await real<object>()),
  api: (path: string, init?: { method?: string }) => {
    calls.push({ path, method: init?.method })
    return Promise.resolve(undefined)
  },
}))

const { AlsoElsewhere } = await import('./AlsoElsewhere')
const { t } = await import('../../i18n')

afterEach(() => {
  cleanup()
  calls.length = 0
})

const here = [{ id: 'itm_OTHER', origin: null }]

describe('a film held twice here (V2)', () => {
  it('lets an administrator show the hidden copy', async () => {
    const tc = t.account.links.also.card
    render(
      <MemoryRouter>
        <AlsoElsewhere itemId="itm_THIS" also={here} card={{ shown: false, chosen: false }} />
      </MemoryRouter>,
    )
    expect(screen.getByText(tc.hidden)).toBeTruthy()
    expect(screen.queryByRole('button', { name: tc.auto })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: tc.choose }))
    await waitFor(() => expect(calls).toEqual([{ path: '/api/v1/admin/items/itm_THIS/card', method: 'PUT' }]))
  })

  it('gives a choice made by hand back to the automatic one', async () => {
    const tc = t.account.links.also.card
    render(
      <MemoryRouter>
        <AlsoElsewhere itemId="itm_THIS" also={here} card={{ shown: true, chosen: true }} />
      </MemoryRouter>,
    )
    expect(screen.getByText(tc.shownChosen)).toBeTruthy()
    expect(screen.queryByRole('button', { name: tc.choose })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: tc.auto }))
    await waitFor(() => expect(calls).toEqual([{ path: '/api/v1/admin/items/itm_THIS/card', method: 'DELETE' }]))
  })

  it('shows nothing of it to an account that is not an administrator', () => {
    render(
      <MemoryRouter>
        <AlsoElsewhere itemId="itm_THIS" also={here} />
      </MemoryRouter>,
    )
    expect(screen.queryByRole('button')).toBeNull()
  })
})
