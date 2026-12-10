import { describe, expect, it } from 'vitest'
import { adminSessionsResource, toSessionView } from './adminSessions'
import type { ApiAdminSession } from './adminSessions'

/* Lectures en cours: the server pushes each session and its end (frontend.md §3.3). */
const effect = (name: string) => adminSessionsResource.events![name] as (list: ApiAdminSession[], payload: unknown) => ApiAdminSession[]
const s = (id: string, position_ms: number) => ({ id, position_ms }) as unknown as ApiAdminSession

describe('playing now, kept by the event stream', () => {
  it('adds a session that starts and moves one that plays', () => {
    const list = effect('sessions.updated')([s('a', 0)], s('b', 0))
    expect(list.map((x) => x.id)).toEqual(['b', 'a'])
    expect(effect('sessions.updated')(list, s('a', 60_000)).find((x) => x.id === 'a')).toMatchObject({ position_ms: 60_000 })
  })

  it('drops a session that ended, whatever the reason', () => {
    expect(effect('sessions.ended')([s('a', 0), s('b', 0)], { id: 'a', state: 'expired' }).map((x) => x.id)).toEqual(['b'])
  })

  it('reads again only while the stream is down', () => {
    expect(adminSessionsResource.poll).toBe(5_000)
    expect(Object.keys(adminSessionsResource.events ?? {})).toEqual(['sessions.updated', 'sessions.ended'])
  })
})

/* Several cards at once (ADR 0061): who does what, on each session's card. */
describe('the card doing a conversion', () => {
  const base = { id: 'a', state: 'playing', mode: 'transcode', reasons: [], position_ms: 0, duration_ms: 1000 } as unknown as ApiAdminSession

  it('names the card, and says when the processor decodes for it', () => {
    expect(toSessionView({ ...base, chain: { chain: 'nvidia', label: 'RTX 3050' } }).card).toBe('RTX 3050')
    expect(toSessionView({ ...base, chain: { chain: 'nvidia', label: 'RTX 3050', hybrid: true } }).card).toContain('RTX 3050')
    expect(toSessionView({ ...base, chain: { chain: 'vaapi:/dev/dri/renderD129' } }).card).toBe('vaapi:/dev/dri/renderD129')
  })

  it('says nothing with a single chain', () => {
    expect(toSessionView(base).card).toBeUndefined()
  })
})
