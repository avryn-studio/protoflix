import { describe, expect, it } from 'vitest'
import type { Link } from '../../../lib/federation'
import { attentions, stateOf } from './areaState'
import type { AreaData } from './areaState'
import type { Report } from './report'
import { inside, outside, routeOf, sectionOf, slugs } from './sections'
import type { SectionId } from './sections'

const nothing: AreaData = { report: undefined, settings: undefined, policy: undefined, guardian: undefined, quality: undefined, updates: undefined, errors: undefined, links: undefined, backup: undefined, destinations: undefined, workers: undefined }

const report = (over: Partial<Report> = {}): Report =>
  ({ database: { state: 'ok' }, engine: { state: 'ok' }, encoding: { hardware: 'none', software: 'available' }, storage: [], ...over }) as unknown as Report

const link = (over: Partial<Link>): Link =>
  ({ id: 'l1', label: '', peer_name: 'Chez Bruno', state: 'active', created_at: new Date().toISOString(), last_seen_at: new Date().toISOString(), route: {}, ...over }) as unknown as Link

describe('les sections du serveur', () => {
  it('ont chacune une adresse, qui mène à elles', () => {
    for (const id of Object.keys(slugs) as SectionId[]) expect(sectionOf(routeOf(id).replace('/admin/serveur/', ''))).toEqual({ id, rest: '' })
    expect(sectionOf('liens/abc')).toEqual({ id: 'links', rest: 'abc' })
    expect(sectionOf('')).toBeNull()
    expect(sectionOf('inconnue')).toBeNull()
  })

  it('se taisent tant que rien n’est lu, et disent quand rien ne répond', () => {
    for (const id of [...inside, ...outside]) expect(stateOf(id, nothing)).toBeUndefined()
    expect(stateOf('links', { ...nothing, links: null })?.tone).toBe('unknown')
  })
})

describe('ce qui demande une décision', () => {
  it('ne compte pas ce qui n’a jamais été réglé', () => {
    expect(attentions(nothing)).toEqual([])
    expect(attentions({ ...nothing, report: report(), links: [], destinations: [] })).toEqual([])
    expect(stateOf('links', { ...nothing, links: [] })?.tone).toBe('quiet')
  })

  it('met le plus grave en premier, et mène à la bonne section', () => {
    const out = attentions({ ...nothing, report: report({ engine: { state: 'missing' }, database: { state: 'down' } } as Partial<Report>), links: [link({ state: 'revoked_by_peer' })] })
    expect(out.map((a) => a.id)).toEqual(['database', 'engine', 'link-l1'])
    expect(out.at(-1)?.to).toBe('/admin/serveur/liens/l1')
    expect(out.at(-1)?.title).toContain('Chez Bruno')
  })
})

describe('le contrôle qualité sur la carte', () => {
  const quality = (over: object) => ({ ...nothing, quality: { files: 1200, checked: 1200, can_read: true, pass: { running: false }, kinds: [], reads: [], open: 0, ignored: 0, ...over } }) as AreaData

  it('dit ce qu’il a trouvé, sans en faire une alerte', () => {
    expect(stateOf('quality', quality({ open: 3 }))).toEqual({ tone: 'info', text: '3 constats à lire' })
    expect(attentions(quality({ open: 3 }))).toEqual([])
    expect(stateOf('quality', quality({}))?.tone).toBe('ok')
    expect(stateOf('quality', quality({ checked: 10, pass: { running: true } }))?.tone).toBe('busy')
    expect(stateOf('quality', quality({ files: 0, checked: 0 }))?.tone).toBe('quiet')
  })
})
