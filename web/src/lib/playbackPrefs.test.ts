// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { invalidate, prefetch, read, resetStore } from '../api/store'
import { preferencesResource } from './playbackPrefs'

type Call = { method: string; url: string; body?: unknown }

/** A server that keeps the preferences (or does not serve the route at all). */
function server(opts: { route: boolean; saved?: unknown }) {
  let saved = opts.saved ?? { audio_languages: [], subtitle_languages: [], subtitle_mode: 'forced_only', max_quality_local: '1080p' }
  const calls: Call[] = []
  vi.stubGlobal('fetch', async (url: string, init: RequestInit = {}) => {
    const method = init.method ?? 'GET'
    const body = init.body ? JSON.parse(String(init.body)) : undefined
    calls.push({ method, url, body })
    if (!opts.route) return new Response(JSON.stringify({ code: 'not_found', title: 'x' }), { status: 404, headers: { 'Content-Type': 'application/json' } })
    if (method === 'PUT') {
      saved = body
      return new Response(null, { status: 204 })
    }
    return new Response(JSON.stringify(saved), { status: 200, headers: { 'Content-Type': 'application/json' } })
  })
  return calls
}

beforeEach(() => {
  localStorage.clear()
  resetStore()
})
afterEach(() => vi.unstubAllGlobals())

describe('account playback preferences', () => {
  it('stay in the browser while the server lacks the route, from the former choices', async () => {
    server({ route: false })
    await prefetch(preferencesResource, 'acc1')
    expect(read(preferencesResource, 'acc1').data).toMatchObject({ home: 'browser', subtitle_languages: ['fr'], subtitle_mode: 'always' })
  })

  it('go to the account once when the server starts keeping them, other fields kept', async () => {
    localStorage.setItem('protoflix.playback.acc1', JSON.stringify({ audio_languages: ['ja'], subtitle_languages: ['fr'], subtitle_mode: 'always' }))
    const calls = server({ route: true })
    await prefetch(preferencesResource, 'acc1')
    const put = calls.find((c) => c.method === 'PUT')
    expect(put?.body).toEqual({ max_quality_local: '1080p', audio_languages: ['ja'], subtitle_languages: ['fr'], subtitle_mode: 'always' })
    expect(read(preferencesResource, 'acc1').data).toMatchObject({ home: 'server', audio_languages: ['ja'] })
    expect(localStorage.getItem('protoflix.playback.acc1')).toBeNull()

    // Read again later: nothing sent this time.
    calls.length = 0
    invalidate(preferencesResource)
    await prefetch(preferencesResource, 'acc1')
    expect(calls.some((c) => c.method === 'PUT')).toBe(false)
  })

  it('leave what the account already saved on the server', async () => {
    const calls = server({ route: true, saved: { audio_languages: ['en'], subtitle_languages: [], subtitle_mode: 'off' } })
    await prefetch(preferencesResource, 'acc1')
    expect(calls.some((c) => c.method === 'PUT')).toBe(false)
    expect(read(preferencesResource, 'acc1').data).toMatchObject({ audio_languages: ['en'], subtitle_mode: 'off' })
  })
})
