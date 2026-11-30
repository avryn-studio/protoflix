import { describe, expect, it } from 'vitest'
import { adminSessionsResource } from './adminSessions'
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
