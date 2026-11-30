// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.fn()
vi.mock('../../lib/api', () => ({ api: (...a: unknown[]) => api(...a), csrfToken: () => 'csrf' }))
vi.mock('../../lib/library', () => ({
  episodeDetail: (id: string) => Promise.resolve({ id }),
  toTitleDetail: (d: { id: string }) => ({
    id: d.id,
    server: { resumeMs: 0, versions: [{ id: 'v1', audio: [{ id: 'a1', language: 'en' }], subtitles: [] }] },
  }),
}))
const autoCapabilities = vi.fn((limit: number | null) => Promise.resolve({ profile: 'web-chromium@1', ...(limit ? { max_bitrate_bps: limit } : {}) }))
vi.mock('./capabilities', () => ({ autoCapabilities: (l: number | null) => autoCapabilities(l) }))
vi.mock('./serverPlayback', () => ({ profile: () => 'web-chromium@1' }))
const prefetch = { prefetchStream: vi.fn(), handOverPrefetched: vi.fn(), dropPrefetched: vi.fn() }
vi.mock('./prefetch', () => ({
  prefetchStream: (u: string, owner: string) => prefetch.prefetchStream(u, owner),
  handOverPrefetched: () => prefetch.handOverPrefetched(),
  dropPrefetched: () => prefetch.dropPrefetched(),
}))

const { carryLimit, dropPrepared, LEASE_MS, prepareEpisode, readyEpisode, takePrepared, warmEpisode } = await import('./nextUp')

const prefs = { audio_languages: [], subtitle_languages: [], subtitle_mode: 'off' as const }
const wish = { itemId: 'ep2', versionId: 'v1', audio: 'a1', start: 0, quality: 'auto' as const }
const posts = () => api.mock.calls.filter(([, o]) => o?.method === 'POST')
const deletes = () => api.mock.calls.filter(([, o]) => o?.method === 'DELETE').map(([u]) => u)
const settle = () => new Promise((r) => setTimeout(r, 0))

beforeEach(() => {
  api.mockReset()
  api.mockImplementation((_url: string, o?: { method?: string }) => Promise.resolve(o?.method === 'POST' ? session : undefined))
  Object.values(prefetch).forEach((f) => f.mockReset())
})
afterEach(() => {
  dropPrepared()
  carryLimit(null)
  vi.useRealTimers()
})

const session = { id: 's-next', delivery: { protocol: 'hls_fmp4', url: '/hls/tok/index.m3u8' } }

describe('the next episode, prepared during the countdown', () => {
  it('opens its session once, as its player would, and hands it over', async () => {
    prepareEpisode('ep2', prefs, 'ses-playing')
    prepareEpisode('ep2', prefs, 'ses-playing') // the countdown said again: the same session
    await settle()
    expect(posts()).toHaveLength(1)
    expect(posts()[0][1].body).toMatchObject({ item_id: 'ep2', version_id: 'v1', audio_track_id: 'a1', start_position_ms: 0, quality: 'auto', follows: 'ses-playing' })
    expect(readyEpisode('ep2')?.id).toBe('ep2')
    // Its first seconds come into memory, and are handed over with it.
    expect(prefetch.prefetchStream).toHaveBeenCalledWith('/hls/tok/index.m3u8', 's-next')
    await expect(takePrepared(wish)).resolves.toMatchObject({ id: 's-next' })
    expect(prefetch.handOverPrefetched).toHaveBeenCalledOnce()
    expect(prefetch.dropPrefetched).not.toHaveBeenCalled()
    // Handed over once: the next asks are its own.
    await expect(takePrepared(wish)).resolves.toBeNull()
    expect(deletes()).toEqual([])
  })

  it('waits for a session still being opened rather than opening a second', async () => {
    let answer: (v: unknown) => void = () => {}
    api.mockImplementation(() => new Promise((r) => (answer = r)))
    prepareEpisode('ep2', prefs)
    await settle()
    const taken = takePrepared(wish)
    answer(session)
    await expect(taken).resolves.toMatchObject({ id: 's-next' })
    expect(posts()).toHaveLength(1)
  })

  it('closes a session that differs from what the player asks', async () => {
    prepareEpisode('ep2', prefs)
    await settle()
    await expect(takePrepared({ ...wish, audio: 'a2' })).resolves.toBeNull()
    expect(deletes()).toEqual(['/api/v1/playback/sessions/s-next'])
  })

  it('closes it when the countdown is cancelled, even before the server answered', async () => {
    let answer: (v: unknown) => void = () => {}
    api.mockImplementation((_u: string, o?: { method?: string }) => (o?.method === 'POST' ? new Promise((r) => (answer = r)) : Promise.resolve()))
    prepareEpisode('ep2', prefs)
    await settle()
    dropPrepared('ep2')
    answer(session)
    await settle()
    expect(deletes()).toEqual(['/api/v1/playback/sessions/s-next'])
    await expect(takePrepared(wish)).resolves.toBeNull()
  })

  it('declares the limit the automatic quality learned on the previous episode', async () => {
    carryLimit(4_000_000)
    prepareEpisode('ep2', prefs)
    await settle()
    expect(autoCapabilities).toHaveBeenLastCalledWith(4_000_000)
    expect(posts()[0][1].body.capabilities).toMatchObject({ max_bitrate_bps: 4_000_000 })
  })

  it('lets go of the downloaded seconds when the countdown is cancelled', async () => {
    prepareEpisode('ep2', prefs)
    await settle()
    dropPrepared('ep2')
    expect(prefetch.dropPrefetched).toHaveBeenCalled()
  })

  it('closes it when nobody takes it within the lease', async () => {
    vi.useFakeTimers()
    prepareEpisode('ep2', prefs)
    await vi.advanceTimersByTimeAsync(LEASE_MS - 1000)
    expect(deletes()).toEqual([])
    await vi.advanceTimersByTimeAsync(2000)
    expect(deletes()).toEqual(['/api/v1/playback/sessions/s-next'])
  })

  it('reads ahead without opening anything on a pointer over « Épisode suivant »', async () => {
    warmEpisode('ep2')
    await settle()
    expect(readyEpisode('ep2')?.id).toBe('ep2')
    expect(posts()).toHaveLength(0)
    await expect(takePrepared(wish)).resolves.toBeNull()
  })

  it('leaves the next player to ask for itself when the server refuses', async () => {
    api.mockImplementation(() => Promise.reject(new Error('too_many_runs')))
    prepareEpisode('ep2', prefs)
    await settle()
    await expect(takePrepared(wish)).resolves.toBeNull()
  })

  it('closes it at once when another episode is opened instead', async () => {
    prepareEpisode('ep2', prefs)
    await settle()
    await expect(takePrepared({ ...wish, itemId: 'ep5' })).resolves.toBeNull()
    await settle()
    expect(deletes()).toEqual(['/api/v1/playback/sessions/s-next'])
  })
})
