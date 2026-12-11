// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { ApiError } from '../../lib/api'
import { loadConsoleText } from '../../i18n/dict'
import type { MigrationReport } from '../../lib/migration'

// The source choice slides its pill with a ResizeObserver, which jsdom lacks.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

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
vi.mock('../../lib/serverSession', () => ({ useServerSession: () => ({ state: 'signed_in', me: { id: 'acc_me', role: 'admin' } }) }))

const { MigrationPage } = await import('./MigrationPage')

beforeAll(() => loadConsoleText())
afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
})

const accounts = [
  { id: 'acc_alice', display_name: 'Alice', state: 'active' },
  { id: 'acc_bob', display_name: 'Bob', state: 'active' },
]

const report = (dry: boolean): MigrationReport => ({
  dry_run: dry,
  source: { kind: 'jellyfin', id: 'x', name: 'Pixel', version: '10.11.2' },
  path_map: [{ from: '/media/films', to: '/srv/films', auto: true }],
  libraries: [{ name: 'Films', kind: 'movies', folders: [{ path: '/media/films', mapped_to: '/srv/films', found: true }] }],
  users: [
    { id: 'u1', name: 'alice', admin: true, disabled: false, account_id: 'acc_alice', account_name: 'Alice', auto: true,
      played: { total: 3, matched: 2 }, in_progress: { total: 1, matched: 1 }, favorites: { total: 2, matched: 1, not_taken: 1 } },
    { id: 'u2', name: 'kid', admin: false, disabled: false, played: { total: 1, matched: 1 }, in_progress: { total: 0, matched: 0 }, favorites: { total: 0, matched: 0 } },
  ],
  items: { total: 7, by_path: 4, by_ids: 1, by_name: 1, unmatched: 1 },
  locked: { total: 0, matched: 0 },
  unmatched: [{ kind: 'movie', title: 'Nowhere', year: 2001, path: '/media/films/Nowhere.mkv', tried: '/srv/films/Nowhere.mkv' }],
  unmatched_total: 1,
  written: dry ? { progress: 0, history: 0, list: 0, locked: 0, kept: 0 } : { progress: 3, history: 2, list: 1, locked: 0, kept: 0 },
})

describe('coming from Plex', () => {
  const plex = (dry: boolean): MigrationReport => ({
    ...report(dry),
    source: { kind: 'plex', id: '9f8e', name: 'Salon', version: '1.41.3' },
    users: [
      { id: '1', name: 'Administrator', admin: true, disabled: false, account_id: 'acc_alice', account_name: 'Alice', auto: true, auto_by: 'admin',
        played: { total: 2, matched: 2 }, in_progress: { total: 1, matched: 1 }, favorites: { total: 0, matched: 0 } },
      { id: '2', name: 'kid', admin: false, disabled: false, partial: true, played: { total: 4, matched: 3 }, in_progress: { total: 0, matched: 0 }, favorites: { total: 0, matched: 0 } },
    ],
    locked: { total: 3, matched: 2 },
    written: dry ? { progress: 0, history: 0, list: 0, locked: 0, kept: 0 } : { progress: 6, history: 5, list: 0, locked: 4, kept: 0 },
  })

  it('asks for the owner’s token, says what other accounts lack, and counts locked metadata', async () => {
    answer = (path) => {
      if (path === '/api/v1/accounts') return accounts
      if (path.endsWith('/preview')) return plex(true)
      if (path.endsWith('/import')) return plex(false)
      return {}
    }
    const view = render(<MigrationPage />, { wrapper: MemoryRouter })
    fireEvent.click(view.getByRole('radio', { name: 'Plex' }))
    expect(view.getByText(/X-Plex-Token=/)).toBeTruthy()
    fireEvent.change(view.getByLabelText(/Adresse|Address/), { target: { value: 'http://nas:32400' } })
    fireEvent.change(view.getByLabelText(/Jeton Plex|Plex token/), { target: { value: 't0ken' } })
    fireEvent.click(view.getByRole('button', { name: /Aperçu à blanc|Dry run/ }))

    await waitFor(() => expect(view.getByText(/rien n’a été écrit, ni ici ni sur Plex|nothing was written, neither here nor on Plex/)).toBeTruthy())
    // plex.tv is not asked unless the administrator agrees.
    expect(calls.find((c) => c.path.endsWith('/preview'))!.body).toEqual({ source: 'plex', url: 'http://nas:32400', api_key: 't0ken', path_map: [], users: {} })
    fireEvent.click(view.getByRole('switch'))
    fireEvent.click(view.getByRole('button', { name: /Relancer l’aperçu|Run the dry run again/ }))
    await waitFor(() => expect(calls.filter((c) => c.path.endsWith('/preview'))).toHaveLength(2))
    expect(calls.filter((c) => c.path.endsWith('/preview'))[1].body).toMatchObject({ source: 'plex', plex_tv: true })
    await waitFor(() => expect(view.getByText(/Métadonnées verrouillées|Locked metadata/)).toBeTruthy())
    expect(view.getByText(/Métadonnées verrouillées|Locked metadata/)).toBeTruthy()
    expect(view.getByText(/2 sur 3|2 of 3/)).toBeTruthy()
    expect(view.getAllByText(/pas ses positions de reprise|not where they stopped/)).toHaveLength(1)
    expect(view.getByText(/Watchlist/)).toBeTruthy()
    expect(view.getByText(/seul administrateur des deux côtés|only administrator on both sides/)).toBeTruthy()

    fireEvent.click(view.getByRole('button', { name: /^Importer$|^Import$/ }))
    await waitFor(() => expect(view.getByRole('status').textContent).toMatch(/4 métadonnées verrouillées|4 locked metadata fields/))
  })

  it('says a server that is not Plex is not Plex', async () => {
    answer = (path) => {
      if (path === '/api/v1/accounts') return accounts
      throw new ApiError(502, 'source_not_plex', 'this server is not a Plex Media Server')
    }
    const view = render(<MigrationPage />, { wrapper: MemoryRouter })
    fireEvent.click(view.getByRole('radio', { name: 'Plex' }))
    fireEvent.change(view.getByLabelText(/Adresse|Address/), { target: { value: 'http://nas:8096' } })
    fireEvent.change(view.getByLabelText(/Jeton Plex|Plex token/), { target: { value: 't0ken' } })
    fireEvent.click(view.getByRole('button', { name: /Aperçu à blanc|Dry run/ }))
    const alert = await view.findByRole('alert')
    expect(alert.textContent).toMatch(/n’est pas un Plex Media Server|is not a Plex Media Server/)
  })
})

describe('coming from Jellyfin', () => {
  it('runs a dry run, then imports with the accounts and folders chosen', async () => {
    answer = (path) => {
      if (path === '/api/v1/accounts') return accounts
      if (path.endsWith('/preview')) return report(true)
      if (path.endsWith('/import')) return report(false)
      return {}
    }
    const view = render(<MigrationPage />, { wrapper: MemoryRouter })
    const read = view.getByRole('button', { name: /Aperçu à blanc|Dry run/ }) as HTMLButtonElement
    expect(read.disabled).toBe(true)
    fireEvent.change(view.getByLabelText(/Adresse|Address/), { target: { value: 'http://pixel:8096' } })
    fireEvent.change(view.getByLabelText(/Clé d’API|API key/), { target: { value: 'k3y' } })
    fireEvent.click(read)

    await waitFor(() => expect(view.getByText(/rien n’a été écrit|nothing was written/)).toBeTruthy())
    expect(calls.find((c) => c.path.endsWith('/preview'))!.body).toEqual({ source: 'jellyfin', url: 'http://pixel:8096', api_key: 'k3y', path_map: [], users: {} })
    expect(view.getByText('Nowhere')).toBeTruthy()
    expect(view.getByText(/proposé|proposed/)).toBeTruthy()
    expect(view.getByText(/1 épisode favori|1 favourite episode/)).toBeTruthy()

    // The kid's history goes to Bob; the folder the server proposed is kept as a rewrite.
    fireEvent.change(view.getByLabelText(/Compte ProtoFlix pour kid|ProtoFlix account for kid/), { target: { value: 'acc_bob' } })
    fireEvent.click(view.getByRole('button', { name: /^Importer$|^Import$/ }))
    // Said where the button is, not only in the summary up the page.
    await waitFor(() => expect(view.getByRole('status').textContent).toMatch(/Import terminé|Import finished/))
    expect(calls.find((c) => c.path.endsWith('/import'))!.body).toEqual({
      source: 'jellyfin',
      url: 'http://pixel:8096',
      api_key: 'k3y',
      path_map: [{ from: '/media/films', to: '/srv/films' }],
      users: { u2: 'acc_bob' },
    })
    expect(view.getByRole('status').textContent).toMatch(/3 états de lecture|3 playback states/)
  })

  it('says why the source refused, in its own words', async () => {
    answer = (path) => {
      if (path === '/api/v1/accounts') return accounts
      throw new ApiError(502, 'source_unauthorized', 'the source server refused the API key')
    }
    const view = render(<MigrationPage />, { wrapper: MemoryRouter })
    fireEvent.change(view.getByLabelText(/Adresse|Address/), { target: { value: 'http://pixel:8096' } })
    fireEvent.change(view.getByLabelText(/Clé d’API|API key/), { target: { value: 'nope' } })
    fireEvent.click(view.getByRole('button', { name: /Aperçu à blanc|Dry run/ }))
    const alert = await view.findByRole('alert')
    expect(alert.textContent).toMatch(/refuse cette clé|refuses this API key/)
  })

  // Review V1, 6.8: the wrong product chosen is not a wrong key.
  it.each([
    { chosen: 'Emby', answered: 'source_is_jellyfin', other: 'Jellyfin', source: 'jellyfin', said: /^Ce serveur est un Jellyfin, pas un Emby : choisissez Jellyfin comme source|^This server is a Jellyfin, not an Emby/ },
    { chosen: 'Jellyfin', answered: 'source_is_emby', other: 'Emby', source: 'emby', said: /^Ce serveur est un Emby, pas un Jellyfin : choisissez Emby comme source|^This server is an Emby, not a Jellyfin/ },
  ])('says the server is $other when $chosen is chosen, and switches in one click', async ({ chosen, answered, other, source, said }) => {
    answer = (path, body) => {
      if (path === '/api/v1/accounts') return accounts
      if ((body as { source: string }).source !== source) throw new ApiError(502, answered, 'this server is another product')
      return report(true)
    }
    const view = render(<MigrationPage />, { wrapper: MemoryRouter })
    fireEvent.click(view.getByRole('radio', { name: chosen }))
    fireEvent.change(view.getByLabelText(/Adresse|Address/), { target: { value: 'http://nas:8096' } })
    fireEvent.change(view.getByLabelText(/Clé d’API|API key/), { target: { value: 'k3y' } })
    fireEvent.click(view.getByRole('button', { name: /Aperçu à blanc|Dry run/ }))
    const alert = await view.findByRole('alert')
    expect(alert.textContent).toMatch(said)
    expect(alert.textContent).not.toMatch(/clé|key/)

    fireEvent.click(view.getByRole('button', { name: new RegExp(`^(Choisir ${other} et relancer|Choose ${other} and try again)$`) }))
    await waitFor(() => expect(view.queryByRole('alert')).toBeNull())
    expect(view.getByRole('radio', { name: other, checked: true })).toBeTruthy()
    await view.findByText(/Pixel/)
    const previews = calls.filter((c) => c.path.endsWith('/preview'))
    expect(previews.map((c) => (c.body as { source: string }).source)).toEqual([source === 'emby' ? 'jellyfin' : 'emby', source])
    expect(previews[1].body).toMatchObject({ url: 'http://nas:8096', api_key: 'k3y' })
  })

  it('reads an Emby server when Emby is chosen, and names it', async () => {
    answer = (path) => {
      if (path === '/api/v1/accounts') return accounts
      throw new ApiError(502, 'source_unreachable', 'the source server does not answer')
    }
    const view = render(<MigrationPage />, { wrapper: MemoryRouter })
    fireEvent.click(view.getByRole('radio', { name: 'Emby' }))
    expect(view.getByText(/Dans Emby|In Emby/)).toBeTruthy()
    fireEvent.change(view.getByLabelText(/Adresse|Address/), { target: { value: 'http://nas:8096' } })
    fireEvent.change(view.getByLabelText(/Clé d’API|API key/), { target: { value: 'k3y' } })
    fireEvent.click(view.getByRole('button', { name: /Aperçu à blanc|Dry run/ }))
    const alert = await view.findByRole('alert')
    expect(alert.textContent).toMatch(/^Emby ne répond pas|^Emby does not answer/)
    expect(calls.find((c) => c.path.endsWith('/preview'))!.body).toMatchObject({ source: 'emby', url: 'http://nas:8096' })
  })
  it('on a new server, creates the library a folder lacks and gives the source admin to the one migrating', async () => {
    const fresh = (): MigrationReport => ({
      ...report(true),
      path_map: null as unknown as MigrationReport['path_map'],
      libraries: [{ name: 'Séries', kind: 'series', folders: [{ path: '/media/Series', mapped_to: '/media/Series', found: false }] }],
      users: [{ ...report(true).users[0], account_id: undefined, account_name: undefined, auto: false }],
      unmatched: null as unknown as MigrationReport['unmatched'],
    })
    answer = (path) => {
      if (path === '/api/v1/accounts') return [...accounts, { id: 'acc_me', display_name: 'Camille', state: 'active' }]
      if (path.endsWith('/preview')) return fresh()
      if (path === '/api/v1/libraries') return { id: 'lib_1' }
      return {}
    }
    const view = render(<MigrationPage />, { wrapper: MemoryRouter })
    fireEvent.change(view.getByLabelText(/Adresse|Address/), { target: { value: 'http://pixel:8096' } })
    fireEvent.change(view.getByLabelText(/Clé d’API|API key/), { target: { value: 'k3y' } })
    fireEvent.click(view.getByRole('button', { name: /Aperçu à blanc|Dry run/ }))

    // Lists the server sends as null do not break the page.
    await waitFor(() => expect(view.getByText(/votre compte|your account/)).toBeTruthy())
    expect((view.getByLabelText(/Compte ProtoFlix pour alice|ProtoFlix account for alice/) as HTMLSelectElement).value).toBe('acc_me')

    fireEvent.click(view.getByRole('button', { name: /Créer la bibliothèque « Séries »|Create the “Séries” library/ }))
    await waitFor(() => expect(view.getByText(/scan en cours|scanning/)).toBeTruthy())
    expect(calls.find((c) => c.path === '/api/v1/libraries')!.body).toEqual({ name: 'Séries', kind: 'series', paths: ['/media/Series'] })
  })
})
