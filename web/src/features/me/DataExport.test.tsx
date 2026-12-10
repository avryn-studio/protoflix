// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'

const calls: { path: string; method?: string; body?: unknown }[] = []
let answer: (path: string, method?: string) => unknown = () => ({ state: 'none' })

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: unknown } = {}) => {
    calls.push({ path, method: init.method, body: init.body })
    try {
      return Promise.resolve(answer(path, init.method))
    } catch (e) {
      return Promise.reject(e)
    }
  },
}))

const { DataExport } = await import('./DataExport')
const { t } = await import('../../i18n')
const td = t.account.dataExport

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
})

const askWith = async (password: string) => {
  fireEvent.click(await screen.findByRole('button', { name: td.ask }))
  fireEvent.change(screen.getByLabelText(t.account.password.current), { target: { value: password } })
  fireEvent.click(screen.getByRole('button', { name: td.prepare }))
}

describe('« Vos données » in « Mon compte » (audit V1, 7.6)', () => {
  it('asks the password, then follows the archive until its link', async () => {
    let made = false
    answer = (path, method) => {
      if (method === 'POST') return { state: 'preparing' }
      if (path === '/api/v1/me/export') return made ? { state: 'ready', size: 2048, ready_at: '2026-12-10T15:00:00Z', expires_at: '2026-12-17T15:00:00Z' } : { state: 'none' }
      return {}
    }
    render(<DataExport />)
    await askWith('secret')
    expect(await screen.findByText(td.preparing)).toBeTruthy()
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ password: 'secret' })
    made = true
    // The page asks again every 2 s while the archive is made.
    const link = await screen.findByRole('link', { name: td.download }, { timeout: 3500 })
    expect(link.getAttribute('href')).toBe('/api/v1/me/export/archive')
    expect(screen.getByRole('button', { name: td.again })).toBeTruthy()
  })

  it('says a wrong password, and keeps the form', async () => {
    answer = (_, method) => {
      if (method === 'POST') throw new ApiError(401, 'invalid_credentials', 'invalid credentials')
      return { state: 'none' }
    }
    render(<DataExport />)
    await askWith('wrong')
    expect(await screen.findByText(td.passwordWrong)).toBeTruthy()
    expect(screen.getByLabelText(t.account.password.current)).toBeTruthy()
  })

  it('says why an archive failed', async () => {
    answer = () => ({ state: 'failed', reason: 'no_room' })
    render(<DataExport />)
    await waitFor(() => expect(screen.getByText(td.failedRoom)).toBeTruthy())
    expect(screen.getByRole('button', { name: td.again })).toBeTruthy()
  })
})
