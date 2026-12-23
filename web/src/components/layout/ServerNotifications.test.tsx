// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ApiNotification } from '../../api/resources/notifications'
import { isUnread, markAllRead } from '../../api/resources/notifications'
import { ServerNotifications, inWords } from './ServerNotifications'

const ago = (h: number) => new Date(Date.now() - h * 3_600_000).toISOString()
const list: ApiNotification[] = [
  { id: 'ntf_3', kind: 'wish.arrived', params: { name: 'Dune : Deuxième partie', item: 'itm_1' }, at: ago(1) },
  { id: 'ntf_2', kind: 'not.known.here', params: {}, at: ago(2) },
  { id: 'ntf_1', kind: 'download.done', params: { name: 'Vacances' }, at: ago(72) },
]

beforeEach(() => {
  localStorage.clear()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  localStorage.clear()
})

describe('the bell on a server', () => {
  it('says a wished film arrived and leads to its page', () => {
    expect(inWords(list[0])).toMatchObject({ body: '« Dune : Deuxième partie » est prêt à être regardé.', to: '/titre/itm_1' })
    expect(inWords(list[1])).toBeNull()
  })

  it('shows them, an older one read already, and marks them read', async () => {
    await act(async () => {
      render(
        <MemoryRouter>
          <ServerNotifications list={list} close={() => {}} />
        </MemoryRouter>,
      )
    })
    expect(screen.getByText('Un film que vous vouliez est arrivé')).toBeTruthy()
    expect(screen.getByText('Vacances')).toBeTruthy()
    // One is news: the unknown kind says nothing, the old one is not new.
    expect(screen.getAllByRole('button', { name: /comme lue/ })).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: /comme lue/ }))
    expect(screen.queryByRole('button', { name: /comme lue/ })).toBeNull()
  })

  it('marks all read up to the latest', () => {
    markAllRead(list)
    const read = JSON.parse(localStorage.getItem('protoflix.data.notifications.read')!)
    expect(list.some((n) => isUnread(n, read))).toBe(false)
    expect(isUnread({ ...list[0], id: 'ntf_4', at: new Date(Date.now() + 1000).toISOString() }, read)).toBe(true)
  })
})
