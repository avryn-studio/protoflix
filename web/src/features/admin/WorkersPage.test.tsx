// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'

const calls: { path: string; method?: string; body?: unknown }[] = []
let workers: { id: string; name: string; created_at: string; last_seen_at: string | null; version: string; types: string[] }[] = []
let internal = true
let refuse: ApiError | null = null

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: unknown } = {}) => {
    calls.push({ path, method: init.method, body: init.body })
    if (init.method === 'POST') {
      if (refuse) return Promise.reject(refuse)
      const w = { id: 'wrk_2', name: (init.body as { name: string }).name, created_at: '2026-12-10T18:00:00Z', last_seen_at: null, version: '', types: [] }
      workers = [...workers, w]
      return Promise.resolve({ worker: w, token: 'pfw1_secret-token', internal_api: internal })
    }
    if (init.method === 'DELETE') {
      workers = workers.filter((w) => !path.endsWith(w.id))
      return Promise.resolve(undefined)
    }
    return Promise.resolve({ workers, internal_api: internal })
  },
}))

const { WorkersPage } = await import('./WorkersPage')
const { workersResource } = await import('./workers')
const { invalidate } = await import('../../api/store')
const { t } = await import('../../i18n')
const tw = t.server.workers

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
  workers = [{ id: 'wrk_1', name: 'Atelier', created_at: '2026-12-01T10:00:00Z', last_seen_at: new Date().toISOString(), version: '1.2.0', types: ['offline.convert'] }]
  internal = true
  refuse = null
  // The page's list is a shared resource: each test reads its own.
  invalidate(workersResource)
})

describe('Gestion › Serveur › Workers distants (ADR 0020)', () => {
  it('lists the workers, with what each does', async () => {
    render(<WorkersPage />)
    expect(await screen.findByText('Atelier')).toBeTruthy()
    expect(screen.getByText(new RegExp(tw.does(tw.types['offline.convert'])))).toBeTruthy()
    expect(screen.queryByText(tw.noInternalApi)).toBeNull()
  })

  it('shows the token once, with its warning, until the admin says it is kept', async () => {
    render(<WorkersPage />)
    fireEvent.change(await screen.findByPlaceholderText(tw.namePlaceholder), { target: { value: 'Salon' } })
    fireEvent.click(screen.getByRole('button', { name: tw.enroll }))
    expect(await screen.findByText('pfw1_secret-token')).toBeTruthy()
    expect(screen.getByText(tw.tokenOnce)).toBeTruthy()
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ name: 'Salon' })
    const done = screen.getByRole('button', { name: t.common.done }) as HTMLButtonElement
    expect(done.disabled).toBe(true)
    fireEvent.click(screen.getByLabelText(tw.kept))
    fireEvent.click(done)
    expect(screen.queryByText('pfw1_secret-token')).toBeNull()
    expect(await screen.findByText('Salon')).toBeTruthy()
  })

  it('says a name already taken', async () => {
    refuse = new ApiError(409, 'name_taken', 'a worker already has this name')
    render(<WorkersPage />)
    fireEvent.change(await screen.findByPlaceholderText(tw.namePlaceholder), { target: { value: 'Atelier' } })
    fireEvent.click(screen.getByRole('button', { name: tw.enroll }))
    expect(await screen.findByText(tw.nameTaken)).toBeTruthy()
  })

  it('revokes only once asked, and can be cancelled', async () => {
    render(<WorkersPage />)
    fireEvent.click(await screen.findByRole('button', { name: tw.revokeLabel('Atelier') }))
    expect(screen.getByText(tw.revokeAsk('Atelier'))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: t.common.cancel }))
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: tw.revokeLabel('Atelier') }))
    fireEvent.click(screen.getByRole('button', { name: tw.revokeConfirm }))
    await waitFor(() => expect(calls.find((c) => c.method === 'DELETE')?.path).toBe('/api/v1/admin/workers/wrk_1'))
  })

  it('warns when the internal API does not listen', async () => {
    internal = false
    render(<WorkersPage />)
    expect(await screen.findByText(tw.noInternalApi)).toBeTruthy()
  })
})
