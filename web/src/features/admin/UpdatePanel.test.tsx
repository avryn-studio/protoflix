// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadConsoleText } from '../../i18n/dict'
import { resetStore } from '../../api/store'
import type { UpdateStatus } from './updates'

const calls: { path: string; method?: string }[] = []
let status: UpdateStatus

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string } = {}) => {
    calls.push({ path, method: init.method })
    return Promise.resolve(path.startsWith('/api/v1/admin/updates') ? status : [])
  },
}))

const { UpdatePanel } = await import('./UpdatePanel')

beforeAll(() => loadConsoleText())
afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
  resetStore()
  status = {
    current_version: '1.1.0',
    managed: true,
    enabled: true,
    policy: 'notify',
    state: 'idle',
    latest: null,
    progress: 0,
    last_check: null,
    last_result: null,
    apps: [
      {
        platform: 'android-tv',
        name: 'Android TV',
        served: { version_code: 18, version_name: '0.2.16', source: 'package' },
        latest: { version_code: 19, version_name: '0.2.17', min_server: '1.1.0', released_at: '2026-12-10T10:00:00Z', size_bytes: 6_800_000 },
        state: 'available',
      },
      {
        platform: 'android-mobile',
        name: 'Android',
        served: { version_code: 17, version_name: '0.3.14', source: 'channel' },
        latest: { version_code: 18, version_name: '0.3.15', min_server: '1.2.0', released_at: '2026-12-10T10:00:00Z', size_bytes: 12_000_000 },
        state: 'needs_server',
      },
    ],
  }
})

describe('the apps of the updates panel (ADR 0063)', () => {
  it('shows each app and takes the newer build on a click', async () => {
    const { findByText, getByText, getByRole, queryByRole } = render(<UpdatePanel />)
    await findByText('Applications')
    getByText('Version 0.2.16, venue avec le serveur')
    getByText('Version 0.3.14, prise depuis la publication du projet')
    getByText(/La version 0\.3\.15 demande ProtoFlix 1\.2\.0/)
    // Only the build this server can take has a button.
    expect(queryByRole('button', { name: 'Prendre la 0.3.15' })).toBeNull()
    fireEvent.click(getByRole('button', { name: 'Prendre la 0.2.17' }))
    await waitFor(() => expect(calls).toContainEqual({ path: '/api/v1/admin/updates/apps/android-tv/take', method: 'POST' }))
  })

  it('says nothing of the apps while updates are off', async () => {
    status = { ...status, enabled: false }
    const { findByText, queryByText } = render(<UpdatePanel />)
    await findByText('Recherche des mises à jour coupée')
    expect(queryByText('Applications')).toBeNull()
  })
})

describe('a server installed by hand', () => {
  it('announces the version and says how, with no install button', async () => {
    status = { ...status, manual_install: true, latest: { version: '1.2.0', released_at: '2026-12-10T10:00:00Z', size_bytes: 30_000_000 } }
    const { findByText, queryByRole } = render(<UpdatePanel />)
    await findByText('ProtoFlix 1.2.0 est disponible')
    await findByText(/installé à la main/)
    expect(queryByRole('button', { name: 'Installer' })).toBeNull()
  })
})
