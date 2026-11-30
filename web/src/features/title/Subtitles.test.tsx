// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'
import type { ServerTitleDetail } from '../../lib/library'

const calls: { path: string; body?: unknown }[] = []
let answer: (path: string, body?: unknown) => unknown = () => ({})

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { body?: unknown } = {}) => {
    calls.push({ path, body: init.body })
    try {
      return Promise.resolve(answer(path, init.body))
    } catch (e) {
      return Promise.reject(e)
    }
  },
}))
vi.mock('../../lib/catalog', () => ({ useActiveModules: () => new Set(['subtitles.opensubtitles']) }))
vi.mock('../../lib/serverSession', () => ({
  useServerSession: () => ({ state: 'signed_in', me: { role: 'admin', policy: { downloads_allowed: false } } }),
}))

const { EpisodeSubtitleFinder } = await import('./Subtitles')

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
})

const series = {
  id: 'itm_series',
  seasons: [
    { n: 1, episodes: [{ n: 1, title: 'Pilote' }, { n: 2, title: 'Suite' }] },
    { n: 2, episodes: [{ n: 1, title: 'Retour' }] },
  ],
  server: { episodes: { '2-1': 'itm_s2e1', '1-2': 'itm_s1e2', '1-1': 'itm_s1e1' }, versions: [] },
} as unknown as ServerTitleDetail

const detail = (id: string) => ({ id, editions: [{ versions: [{ id: `ver_${id}`, subtitles: [] }] }] })

describe('subtitles of an episode', () => {
  it('searches the episode picked, with its own version, and shows what is left today', async () => {
    answer = (path) => {
      if (path.endsWith('/subtitles/search'))
        return { results: [{ id: '7', language: 'fr', release: 'R', downloads: 1, hearing_impaired: false, hash_match: true, machine_made: false, saved: true }], quota: { remaining: 3 } }
      return detail(path.split('/').pop()!)
    }
    const view = render(<EpisodeSubtitleFinder t={series} />)
    const select = view.getByRole('combobox') as HTMLSelectElement
    // Episodes in their order, the first picked.
    expect([...select.options].map((o) => o.value)).toEqual(['1-1', '1-2', '2-1'])
    expect(select.options[1].textContent).toContain('Suite')
    fireEvent.change(select, { target: { value: '2-1' } })
    const search = view.getByRole('button', { name: /Chercher|Search/ })
    await waitFor(() => expect((search as HTMLButtonElement).disabled).toBe(false))
    fireEvent.click(search)
    await waitFor(() => expect(view.getByText(/3 téléchargements restants|3 downloads left/)).toBeTruthy())
    const sent = calls.find((c) => c.path.endsWith('/subtitles/search'))!
    expect(sent.path).toBe('/api/v1/items/itm_s2e1/subtitles/search')
    expect((sent.body as { version_id: string }).version_id).toBe('ver_itm_s2e1')
    // Already kept: not offered again.
    expect((view.getByRole('button', { name: /Ajouté|Added/ }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('words a spent quota itself, with when it comes back', async () => {
    answer = (path) => {
      if (path.endsWith('/subtitles/search')) throw new ApiError(429, 'subtitles_quota', 'texte du module', 3600)
      return detail(path.split('/').pop()!)
    }
    const view = render(<EpisodeSubtitleFinder t={series} />)
    const search = view.getByRole('button', { name: /Chercher|Search/ })
    await waitFor(() => expect((search as HTMLButtonElement).disabled).toBe(false))
    fireEvent.click(search)
    const alert = await view.findByRole('alert')
    expect(alert.textContent).not.toContain('texte du module')
    expect(alert.textContent).toMatch(/épuisés|used up/)
    expect(view.getByText(/Plus aucun téléchargement|No downloads/)).toBeTruthy()
  })
})
