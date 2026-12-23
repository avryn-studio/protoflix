// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'
import type { Destination } from './notificationDestinations'

const calls: { path: string; method?: string; body?: Record<string, unknown> }[] = []
let list: Destination[] = []
let refuse: ApiError | null = null
let trial = ''

const dest = (d: Partial<Destination>): Destination => ({
  id: 'ntd_1', kind: 'discord', name: 'Salon', events: ['job.failed'], local_network: false, enabled: true, has_token: false,
  state: 'ok', error: '', error_at: null, last_sent_at: null, created_at: '2026-12-21T10:00:00Z', ...d,
})

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: Record<string, unknown> } = {}) => {
    calls.push({ path, method: init.method, body: init.body })
    if (init.method && refuse) return Promise.reject(refuse)
    if (path.endsWith('/test')) return Promise.resolve({ sent: !trial, error: trial })
    if (init.method === 'POST') {
      const d = dest({ ...(init.body as Partial<Destination>), id: 'ntd_2' })
      list = [...list, d]
      return Promise.resolve({ destination: d, ...(d.kind === 'webhook' && { secret: 'pfwh_once' }) })
    }
    if (init.method === 'PATCH') return Promise.resolve({ destination: list[0] })
    if (init.method === 'DELETE') {
      list = []
      return Promise.resolve(undefined)
    }
    return Promise.resolve({ destinations: list, events: ['guardian.alert', 'job.failed', 'update.available', 'download.done'] })
  },
}))
// jsdom has none; the service chooser measures its pill.
vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })

const said: string[] = []
vi.mock('../../design/primitives/toast', () => ({ toast: (s: string) => said.push(s) }))

const { NotificationDestinationsPage } = await import('./NotificationDestinationsPage')
const { destinationsResource } = await import('./notificationDestinations')
const { destinationAttention } = await import('./overview')
const { invalidate } = await import('../../api/store')
const { t } = await import('../../i18n')
const to = t.server.outside

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
  said.length = 0
  list = [dest({})]
  refuse = null
  trial = ''
  invalidate(destinationsResource)
})
const sent = (method: string) => calls.find((c) => c.method === method)

describe('Gestion › Serveur › Notifications ailleurs (ADR 0034)', () => {
  it('adds a webhook of the home network and shows its secret once', async () => {
    list = []
    render(<NotificationDestinationsPage />)
    fireEvent.click(await screen.findByRole('radio', { name: 'Webhook' }))
    fireEvent.change(screen.getByLabelText(to.fields.webhook.url), { target: { value: ' http://192.168.1.20:8123/api/webhook/x ' } })
    fireEvent.click(screen.getByRole('switch', { name: new RegExp(to.local) }))
    fireEvent.click(screen.getByRole('switch', { name: to.events['download.done'] }))
    fireEvent.click(screen.getByRole('button', { name: to.add }))
    expect(await screen.findByText('pfwh_once')).toBeTruthy()
    expect(sent('POST')?.body).toEqual({
      kind: 'webhook', name: 'Webhook', url: 'http://192.168.1.20:8123/api/webhook/x', local_network: true,
      events: ['guardian.alert', 'job.failed', 'update.available', 'download.done'],
    })
    fireEvent.click(screen.getByRole('button', { name: to.secretKept }))
    expect(screen.queryByText('pfwh_once')).toBeNull()
  })

  it('says a refusal beside its field', async () => {
    list = []
    refuse = new ApiError(422, 'destination_chat_invalid', 'chat')
    render(<NotificationDestinationsPage />)
    fireEvent.click(await screen.findByRole('radio', { name: 'Telegram' }))
    fireEvent.click(screen.getByRole('button', { name: to.add }))
    await screen.findByText(to.refusals.others.destination_chat_invalid)
    expect(screen.getByLabelText(to.chat).getAttribute('aria-invalid')).toBe('true')
  })

  it('changes a name without asking for the address again', async () => {
    render(<NotificationDestinationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: to.editLabel('Salon') }))
    expect((screen.getByLabelText(to.fields.discord.url) as HTMLInputElement).value).toBe('')
    fireEvent.change(screen.getByLabelText(to.name), { target: { value: 'Famille' } })
    fireEvent.click(screen.getByRole('button', { name: t.common.save }))
    await waitFor(() => expect(sent('PATCH')?.body).toEqual({ name: 'Famille', events: ['job.failed'] }))
  })

  it('sends a trial and says its result', async () => {
    render(<NotificationDestinationsPage />)
    const button = await screen.findByRole('button', { name: to.testLabel('Salon') })
    fireEvent.click(button)
    await waitFor(() => expect(said).toEqual([to.testSent('Salon')]))
    trial = 'timeout'
    await waitFor(() => expect((screen.getByRole('button', { name: to.testLabel('Salon') }) as HTMLButtonElement).disabled).toBe(false))
    fireEvent.click(screen.getByRole('button', { name: to.testLabel('Salon') }))
    await waitFor(() => expect(said[1]).toBe(to.testFailed('Salon', to.reasons.timeout)))
  })

  it('says why one was set aside, here and on the overview', async () => {
    list = [dest({ state: 'set_aside', error: 'unauthorized' })]
    render(<NotificationDestinationsPage />)
    expect(await screen.findByText(new RegExp(to.reasons.unauthorized))).toBeTruthy()
    expect(destinationAttention([...list, dest({}), dest({ state: 'set_aside', error: 'timeout', enabled: false })]).map((a) => a.title)).toEqual([to.attention('Salon')])
  })

  it('removes only once asked', async () => {
    render(<NotificationDestinationsPage />)
    fireEvent.click(await screen.findByRole('button', { name: to.removeLabel('Salon') }))
    expect(sent('DELETE')).toBeUndefined()
    fireEvent.click(screen.getByRole('button', { name: to.remove }))
    await waitFor(() => expect(sent('DELETE')?.path).toBe('/api/v1/admin/notification-destinations/ntd_1'))
  })
})
