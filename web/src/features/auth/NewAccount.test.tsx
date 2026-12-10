// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewAccount, type NewAccountValues } from './NewAccount'

afterEach(cleanup)

// The first run proposes the name the server gives itself, « ProtoFlix (machine) », as every app shows it;
// left as is, none is saved and the name keeps following the machine (decided by the owner, 2026-12-10).
function fill(defaultServer: string, server?: string) {
  const submit = vi.fn<(v: NewAccountValues) => Promise<void>>(() => Promise.resolve())
  const { container } = render(
    <MemoryRouter>
      <NewAccount withCode defaultServer={defaultServer} welcome="" lead="" title="" submitLabel="ok" busyLabel="" footnote="" submit={submit} />
    </MemoryRouter>,
  )
  const input = (sel: string) => container.querySelector(sel) as HTMLInputElement
  const code = input('input[autocomplete="one-time-code"]')
  const srv = input('input[aria-describedby="account-server-hint"]')
  expect(srv.value).toBe(defaultServer)
  fireEvent.change(code, { target: { value: 'K7QM-2XPA-9RTV' } })
  if (server !== undefined) fireEvent.change(srv, { target: { value: server } })
  fireEvent.change(input('input[autocomplete="nickname"]'), { target: { value: 'Alex' } })
  fireEvent.change(input('input[autocomplete="username"]'), { target: { value: 'alex@example.test' } })
  for (const p of Array.from(container.querySelectorAll('input[autocomplete="new-password"]'))) fireEvent.change(p, { target: { value: 'correct horse battery' } })
  fireEvent.submit(container.querySelector('form')!)
  return submit
}

describe('NewAccount, the server name of the first run', () => {
  it('saves none when the proposed one is kept', async () => {
    const submit = fill('ProtoFlix (salon)')
    await waitFor(() => expect(submit).toHaveBeenCalled())
    expect(submit.mock.calls[0][0].server).toBe('')
  })

  it('saves the one typed instead, whole', async () => {
    const submit = fill('ProtoFlix (salon)', 'Maison')
    await waitFor(() => expect(submit).toHaveBeenCalled())
    expect(submit.mock.calls[0][0].server).toBe('Maison')
  })
})
