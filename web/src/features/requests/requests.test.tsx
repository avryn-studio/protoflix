// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminTitleRequest, RequestTitle, RequestTitleDetail, TitleRequest } from '../../api/resources/requests'
import { ApiError } from '../../lib/api'

const calls: { path: string; method?: string; body?: unknown }[] = []
let mine: TitleRequest[] = []
let found: RequestTitle[] = []
let detail: RequestTitleDetail
let all: AdminTitleRequest[] = []
let refuse: ApiError | null = null
let modules = new Set<string>()

const film: RequestTitle = { id: 'movie-603', kind: 'movie', title: 'Phare', year: 1999, overview: 'Un gardien.', poster_url: null, item_id: null, asked: [] }
const series: RequestTitle = { ...film, id: 'series-12', kind: 'series', title: 'Marées', year: 2020 }
const asked = (r: Partial<TitleRequest> = {}): TitleRequest => ({
  id: 'ask_1', title_id: 'movie-603', kind: 'movie', title: 'Phare', year: 1999, season: null, poster_url: null, state: 'pending', reason: '', note: '',
  asked_at: '2026-12-21T10:00:00Z', decided_at: null, arrived_at: null, item_id: null, ...r,
})
const entry = (r: Partial<AdminTitleRequest> = {}): AdminTitleRequest => ({
  id: 'req_1', title_id: 'movie-603', kind: 'movie', title: 'Phare', year: 1999, season: null, poster_url: null, state: 'pending', reason: '',
  created_at: '2026-12-21T10:00:00Z', decided_at: null, arrived_at: null, item_id: null,
  askers: [{ account_id: 'acc_1', display_name: 'Camille', color: '#7c8cff', note: 'Pour dimanche', asked_at: '2026-12-21T10:00:00Z', arrived_at: null, can_open: false }], ...r,
})

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: unknown } = {}) => {
    calls.push({ path, method: init.method, body: init.body })
    if (refuse && (init.method || path.includes('/search'))) return Promise.reject(refuse)
    if (path.includes('/requests/search')) return Promise.resolve({ items: found })
    if (path.includes('/requests/titles/')) return Promise.resolve(detail)
    if (path === '/api/v1/admin/requests') return Promise.resolve({ items: all })
    if (path === '/api/v1/me/requests' && !init.method) return Promise.resolve({ items: mine, waiting: mine.length, waiting_max: 10 })
    return Promise.resolve(undefined)
  },
}))
vi.mock('../../lib/catalog', async (real) => ({ ...(await real<typeof import('../../lib/catalog')>()), useActiveModules: () => modules }))
vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
const said: string[] = []
vi.mock('../../design/primitives/toast', () => ({ toast: (s: string) => said.push(s) }))

const { RequestsPage } = await import('./RequestsPage')
const { AdminRequestsPage } = await import('./AdminRequestsPage')
const { sayNotice } = await import('./notice')
const { downloadSearch, requestError, whatOf, words } = await import('./words')
const res = await import('../../api/resources/requests')
const { invalidate } = await import('../../api/store')
const { loadLocale, setLocale } = await import('../../i18n')

beforeAll(() => loadLocale('en'))
afterEach(async () => {
  cleanup()
  await setLocale('fr')
})
beforeEach(() => {
  calls.length = 0
  said.length = 0
  mine = []
  found = [film]
  detail = { ...film, seasons: [] }
  all = [entry()]
  refuse = null
  modules = new Set(['requests'])
  for (const r of [res.myRequestsResource, res.requestSearchResource, res.requestTitleResource, res.adminRequestsResource]) invalidate(r)
})
const sent = (method: string) => calls.find((c) => c.method === method)
const page = (at = '/demandes?q=phare') => render(<MemoryRouter initialEntries={[at]}><RequestsPage /></MemoryRouter>)
const admin = () => render(<MemoryRouter><AdminRequestsPage /></MemoryRouter>)

describe('Demandes (ADR 0071)', () => {
  it('asks for a film found by its title, with a note', async () => {
    page()
    fireEvent.click(await screen.findByRole('button', { name: 'Demander « Phare »' }))
    const note = await screen.findByLabelText('Un mot (facultatif)')
    fireEvent.change(note, { target: { value: 'En VO' } })
    fireEvent.click(screen.getByRole('button', { name: 'Envoyer la demande' }))
    await waitFor(() => expect(said).toEqual(['Votre demande pour « Phare » est envoyée.']))
    expect(sent('POST')).toEqual({ path: '/api/v1/me/requests', method: 'POST', body: { title_id: 'movie-603', note: 'En VO' } })
  })

  it('offers only the seasons that are neither here nor asked for', async () => {
    found = [{ ...series, item_id: 'itm_9' }]
    detail = {
      ...series, item_id: 'itm_9', asked: [{ id: 'ask_2', season: 2, state: 'pending' }],
      seasons: [1, 2, 3].map((number) => ({ number, title: '', year: 2019 + number, episodes: 8, here: number === 1 })),
    }
    page('/demandes?q=marees')
    fireEvent.click(await screen.findByRole('button', { name: 'Demander une saison, Marées' }))
    const pick = (await screen.findByLabelText('Ce que vous demandez')) as HTMLSelectElement
    expect([...pick.options].filter((o) => !o.disabled).map((o) => o.text)).toEqual(['Saison 3 · 2022 · 8 épisodes'])
    fireEvent.click(screen.getByRole('button', { name: 'Envoyer la demande' }))
    await waitFor(() => expect(sent('POST')?.body).toEqual({ title_id: 'series-12', note: '', season: 3 }))
  })

  it('takes a typed season when the source lists none', async () => {
    found = [series]
    detail = { ...series, seasons: [] }
    page('/demandes?q=marees')
    fireEvent.click(await screen.findByRole('button', { name: 'Demander « Marées »' }))
    fireEvent.change(await screen.findByLabelText('Numéro de la saison (facultatif)'), { target: { value: '4' } })
    fireEvent.click(screen.getByRole('button', { name: 'Envoyer la demande' }))
    await waitFor(() => expect(sent('POST')?.body).toEqual({ title_id: 'series-12', note: '', season: 4 }))
  })

  it('leads to the page of a film already here, and offers nothing else', async () => {
    found = [{ ...film, item_id: 'itm_7' }]
    page()
    expect((await screen.findByRole('link', { name: 'Voir la fiche, Phare' })).getAttribute('href')).toBe('/titre/itm_7')
    expect(screen.queryByRole('button', { name: /Demander/ })).toBeNull()
  })

  it('keeps the dialog and says why the server refused', async () => {
    page()
    fireEvent.click(await screen.findByRole('button', { name: 'Demander « Phare »' }))
    await screen.findByLabelText('Un mot (facultatif)')
    refuse = new ApiError(409, 'request_limit_reached', 'Too many')
    fireEvent.click(screen.getByRole('button', { name: 'Envoyer la demande' }))
    expect((await screen.findByRole('alert')).textContent).toContain('Trop de vos demandes attendent')
  })

  it('shows the answers received, and withdraws a request', async () => {
    mine = [asked(), asked({ id: 'ask_3', title: 'Digue', state: 'refused', reason: 'Plus de place', decided_at: '2026-12-21T11:00:00Z' })]
    page('/demandes')
    expect(await screen.findByText('Plus de place')).toBeTruthy()
    expect(screen.getByText('2 sur 10 en attente de réponse')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Retirer ma demande pour « Phare (1999) »' }))
    await waitFor(() => expect(sent('DELETE')?.path).toBe('/api/v1/me/requests/ask_1'))
  })

  it('says so when the module is off', async () => {
    modules = new Set()
    refuse = null
    const off = new ApiError(403, 'module_disabled', 'off')
    const { myRequestsResource } = res
    const real = myRequestsResource.fetch
    myRequestsResource.fetch = () => Promise.reject(off)
    invalidate(myRequestsResource)
    page('/demandes')
    expect(await screen.findByText('Les demandes ne sont pas ouvertes sur ce serveur')).toBeTruthy()
    myRequestsResource.fetch = real
  })
})

describe('Gestion › Demandes', () => {
  it('shows who asks, accepts, and refuses with a word', async () => {
    admin()
    expect(await screen.findByText('Camille')).toBeTruthy()
    expect(screen.getByText('« Pour dimanche »')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Refuser « Phare (1999) »' }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'Pas de place' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Refuser' }))
    await waitFor(() => expect(sent('PATCH')).toEqual({ path: '/api/v1/admin/requests/req_1', method: 'PATCH', body: { state: 'refused', reason: 'Pas de place' } }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    calls.length = 0
    fireEvent.click(screen.getByRole('button', { name: 'Accepter « Phare (1999) »' }))
    await waitFor(() => expect(sent('PATCH')?.body).toEqual({ state: 'accepted', reason: '' }))
  })

  it('opens the downloads search from an accepted request, only when it exists', async () => {
    all = [entry({ state: 'accepted' })]
    const { unmount } = admin()
    await screen.findByText('Camille')
    expect(screen.queryByRole('link', { name: /téléchargements/ })).toBeNull()
    unmount()
    modules = new Set(['requests', 'downloads', 'search.torznab'])
    admin()
    expect((await screen.findByRole('link', { name: /téléchargements/ })).getAttribute('href')).toBe('/telechargements?q=Phare%201999')
  })

  it('says who does not see a title that is here', async () => {
    all = [entry({ state: 'accepted', item_id: 'itm_7' })]
    admin()
    expect(await screen.findByText(/Pas visible pour Camille/)).toBeTruthy()
  })
})

describe('the words', () => {
  it('say what a request is about, and what to look for', () => {
    expect(whatOf({ title: 'Marées', year: 2020, season: 2 })).toBe('Marées (2020), saison 2')
    expect(downloadSearch({ title: 'Marées', year: 2020, season: 2 })).toBe('Marées S02')
    expect(downloadSearch({ title: 'Marées', year: 2020, season: 0 })).toBe('Marées')
    expect(downloadSearch({ title: 'Phare', year: null, season: null })).toBe('Phare')
  })

  it('turn a notification into a line that leads somewhere, in both languages', async () => {
    const n = (kind: string, params: Record<string, string>) => sayNotice({ id: 'ntf_1', kind, params, at: '2026-12-21T10:00:00Z' }, true, new Date('2026-12-21T12:00:00Z'))
    expect(n('request.new', { title: 'Phare', year: '1999', from: 'Camille' })).toMatchObject({ title: 'Phare (1999)', body: 'Demandé par Camille', to: '/admin/demandes', today: true })
    expect(n('title.arrived', { title: 'Marées', season: '2', item: 'itm_7' })).toMatchObject({ title: 'Marées, saison 2', to: '/titre/itm_7' })
    await setLocale('en')
    expect(n('request.refused', { title: 'Phare' })).toMatchObject({ body: 'Your request is refused', to: '/demandes' })
    expect(requestError(new ApiError(409, 'request_already_here', 'x'))).toBe(words().errors.here)
  })
})
