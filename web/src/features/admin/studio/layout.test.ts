import { describe, expect, it } from 'vitest'
import { arrange, arrangeByEvent, shapeOf } from './layout'
import { typeKind } from './pins'
import { problemsOf } from './problems'
import type { Check } from './api'
import type { NodeInfo, Scope } from './model'

const run: NodeInfo = { inputs: [], outputs: [{ name: 'value', type: 'text' }], exec_outputs: ['then'], exec: true }
const event: NodeInfo = { inputs: [], outputs: [], exec_outputs: ['then'], exec: false }
const pure: NodeInfo = { inputs: [], outputs: [{ name: 'value', type: 'text' }], exec_outputs: [], exec: false }
const name = (n: string) => n

describe('tidying', () => {
  it('puts the events first, each step after the one that runs it, and a value before its reader', () => {
    const scope: Scope = {
      nodes: [
        { id: 'b', card: 'x', at: [0, 0] },
        { id: 'v', card: 'x', at: [0, 0] },
        { id: 'ev', card: 'event.x', at: [500, 500] },
        { id: 'a', card: 'x', at: [0, 0] },
      ],
      links: [
        { from: 'ev.then', to: 'a.exec' },
        { from: 'a.then', to: 'b.exec' },
        { from: 'v.value', to: 'b.text' },
      ],
    }
    const shapes = {
      ev: shapeOf(event, { kind: 'event.x', family: 'event', label: {}, event: true }, 'Event', name),
      a: shapeOf(run, undefined, 'Step a', name),
      b: shapeOf(run, undefined, 'Step b', name),
      v: shapeOf(pure, undefined, 'Value', name),
    }
    const at = arrange(scope, shapes)
    expect(at.ev[0]).toBeLessThan(at.a[0])
    expect(at.a[0]).toBeLessThan(at.b[0])
    expect(at.v[0]).toBeLessThan(at.b[0])
    expect(at.v[0]).toBeGreaterThan(at.ev[0])
  })

  it('sizes a card after its title, within bounds', () => {
    const small = shapeOf(pure, undefined, 'A', name)
    const long = shapeOf(pure, undefined, 'A very long title that would never fit on a card at all', name)
    expect(small.width).toBeGreaterThanOrEqual(188)
    expect(long.width).toBeLessThanOrEqual(300)
    expect(small.role).toBe('pure')
  })
})

describe('types', () => {
  it('colours a list by its element, and the unknown as any', () => {
    expect(typeKind('list<text>')).toEqual({ kind: 'text', list: true })
    expect(typeKind('json')).toEqual({ kind: 'record', list: false })
    expect(typeKind('T')).toEqual({ kind: 'any', list: false })
    expect(typeKind('weird')).toEqual({ kind: 'any', list: false })
  })
})

describe('problems', () => {
  it('lists every card in error once, and what is wrong with the module', () => {
    const check = {
      nodes: { '': { a: { inputs: [], outputs: [], exec_outputs: [], exec: true, error: { code: 'x', message: 'bad a' } } } },
      error: { code: 'x', message: 'bad a', node: 'a' },
      manifest_error: 'no name',
      capabilities_error: 'why',
    } as unknown as Check
    const list = problemsOf(check)
    expect(list.filter((p) => p.node === 'a')).toHaveLength(1)
    expect(list.filter((p) => p.tab === 'module')).toHaveLength(2)
    expect(problemsOf(null)).toEqual([])
  })
})

describe('tidying by starting point', () => {
  it('gives each event and what it runs a band of its own, framed with its name', () => {
    const ev = { kind: 'event.x', family: 'event', label: {}, event: true }
    const scope: Scope = {
      nodes: [
        { id: 'e1', card: 'event.x', at: [0, 0] },
        { id: 'a', card: 'x', at: [900, 900] },
        { id: 'v', card: 'x', at: [0, 900] },
        { id: 'e2', card: 'event.x', at: [0, 300] },
        { id: 'b', card: 'x', at: [0, 0] },
        { id: 'lost', card: 'x', at: [0, 0] },
      ],
      links: [
        { from: 'e1.then', to: 'a.exec' },
        { from: 'v.value', to: 'a.text' },
        { from: 'e2.then', to: 'b.exec' },
      ],
    }
    const shapes = {
      e1: shapeOf(event, ev, 'One', name),
      e2: shapeOf(event, ev, 'Two', name),
      a: shapeOf(run, undefined, 'A', name),
      b: shapeOf(run, undefined, 'B', name),
      v: shapeOf(pure, undefined, 'V', name),
      lost: shapeOf(pure, undefined, 'Lost', name),
    }
    const { places, frames } = arrangeByEvent(scope, shapes, (n) => `Band ${n.id}`)
    expect(frames.map((f) => f.text)).toEqual(['Band e1', 'Band e2'])
    // Each band's cards inside its frame; the frames apart; what no event reaches in none.
    const inside = (id: string, f: (typeof frames)[number]) =>
      places[id][0] >= f.at[0] && places[id][0] < f.at[0] + f.size![0] && places[id][1] >= f.at[1] && places[id][1] < f.at[1] + f.size![1]
    for (const id of ['e1', 'a', 'v']) expect(inside(id, frames[0])).toBe(true)
    for (const id of ['e2', 'b']) expect(inside(id, frames[1])).toBe(true)
    const [f, g] = frames
    const apart = f.at[0] + f.size![0] <= g.at[0] || g.at[0] + g.size![0] <= f.at[0] || f.at[1] + f.size![1] <= g.at[1] || g.at[1] + g.size![1] <= f.at[1]
    expect(apart).toBe(true)
    expect(frames.some((fr) => inside('lost', fr))).toBe(false)
  })
})
