// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'
import type { BackupState } from './backup'

vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })

const calls: { path: string; method?: string; body?: Record<string, unknown> }[] = []
let refuse: ApiError | null = null
const place = {
  id: 'bkd_1', kind: 's3' as const, label: 'coffre (s3.example)', keep: 7, last_attempt_at: null, last_success_at: null, last_size_bytes: 0, copies: 0, skipped_files: 0, failures: 0, next_at: null,
  s3: { endpoint: 'https://s3.example', region: 'eu', bucket: 'coffre', access_key_id: 'AK' },
}
const empty: BackupState = { key: null, schedule: { enabled: true, every_days: 1, hour: 4 }, next_at: null, running: false, destinations: [] }
const keyed: BackupState = { ...empty, key: { id: '0011223344556677', created_at: '2026-12-01T10:00:00Z' } }
let state = empty

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: Record<string, unknown> } = {}) => {
    calls.push({ path, method: init.method, body: init.body })
    if (init.method && refuse) return Promise.reject(refuse)
    if (path.endsWith('/key') && init.method === 'PUT') state = keyed
    return Promise.resolve(path.endsWith('/key/check') ? { id: 'ffff', matches: false } : state)
  },
}))

const { BackupPage } = await import('./BackupPage')
const { backupResource, headline } = await import('./backup')
const { invalidate } = await import('../../api/store')
const { t } = await import('../../i18n')
const tb = t.server.backup

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
  refuse = null
  state = empty
  invalidate(backupResource)
})

describe('Gestion › Serveur › Sauvegarde hors site (ADR 0070)', () => {
  it('says what is not saved and what losing the key costs, before anything is set', async () => {
    render(<BackupPage />)
    expect(await screen.findByText(tb.contentOut)).toBeTruthy()
    expect(screen.getByText(tb.keyLost)).toBeTruthy()
    expect((screen.getByRole('button', { name: tb.add }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('sends the key only once its end was typed back', async () => {
    render(<BackupPage />)
    fireEvent.click(await screen.findByRole('button', { name: tb.keyCreate }))
    const key = screen.getByLabelText(tb.keyLabel, { selector: 'code' }).textContent!
    fireEvent.change(screen.getByLabelText(tb.password), { target: { value: 'pw' } })
    fireEvent.change(screen.getByLabelText(tb.keyLast), { target: { value: 'nope' } })
    fireEvent.click(screen.getByRole('button', { name: tb.keyUse }))
    expect(await screen.findByText(tb.keyLastWrong)).toBeTruthy()
    expect(calls.some((c) => c.method === 'PUT')).toBe(false)
    fireEvent.change(screen.getByLabelText(tb.keyLast), { target: { value: key.slice(-4).toLowerCase() } })
    fireEvent.click(screen.getByRole('button', { name: tb.keyUse }))
    await waitFor(() => expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ recovery_key: key, password: 'pw' }))
    expect(await screen.findByText(new RegExp(keyed.key!.id))).toBeTruthy()
    expect(screen.queryByText(key)).toBeNull()
  })

  it('says why a storage was refused, in the page’s words', async () => {
    state = keyed
    render(<BackupPage />)
    fireEvent.click(await screen.findByRole('button', { name: tb.add }))
    fireEvent.click(screen.getByRole('radio', { name: tb.kinds.s3 }))
    for (const [label, value] of [[tb.endpoint, 'https://s3.example'], [tb.bucket, 'coffre'], [tb.accessKey, 'AK'], [tb.secretKey, 'SK'], [tb.password, 'pw']]) {
      fireEvent.change(screen.getByLabelText(label), { target: { value } })
    }
    refuse = new ApiError(422, 'backup_s3_denied', 'refused')
    fireEvent.click(screen.getByRole('button', { name: tb.save }))
    expect(await screen.findByText(tb.reasons.s3_denied)).toBeTruthy()
    expect(calls.find((c) => c.method === 'POST')?.body).toMatchObject({ kind: 's3', keep: 7, secret_access_key: 'SK', s3: { bucket: 'coffre' } })
  })

  it('shows a failing destination with its reason and its last success', async () => {
    state = { ...keyed, destinations: [{ ...place, failures: 3, last_error: 'folder_not_mounted', last_success_at: '2026-12-01T04:00:00Z', copies: 4 }] }
    render(<BackupPage />)
    expect(await screen.findByText(new RegExp(tb.failures(3)))).toBeTruthy()
    expect(screen.getByText(tb.head.failing(1))).toBeTruthy()
    expect(screen.getByText(tb.copies(4, 7))).toBeTruthy()
  })

  it('promises only what holds for every destination', () => {
    const at = (last_success_at: string | null) => ({ ...place, last_success_at })
    expect(headline({ ...keyed, destinations: [at('2026-12-03T04:00:00Z'), at('2026-12-01T04:00:00Z')] })).toEqual({ kind: 'good', at: '2026-12-01T04:00:00Z' })
    expect(headline({ ...keyed, destinations: [at('2026-12-03T04:00:00Z'), at(null)] }).kind).toBe('waiting')
  })
})
