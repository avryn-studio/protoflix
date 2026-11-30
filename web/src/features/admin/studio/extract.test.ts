import { describe, expect, it } from 'vitest'
import { extractFunction } from './extract'
import type { Graph } from './model'

// An event, then: read a setting, format it, write it to the log; then a page.
const graph: Graph = {
  format: 1,
  nodes: [
    { id: 'ev', card: 'event.surface_render', config: { surface: 'page' }, at: [0, 0] },
    { id: 'url', card: 'settings.get', config: { key: 'url' }, at: [100, 200] },
    { id: 'fmt', card: 'text.format', at: [300, 200] },
    { id: 'log', card: 'log.write', at: [500, 0] },
    { id: 'notice', card: 'ui.notice', at: [700, 200] },
    { id: 'ret', card: 'return.page', at: [900, 0] },
  ],
  links: [
    { from: 'ev.then', to: 'log.exec' },
    { from: 'url.value', to: 'fmt.url' },
    { from: 'fmt.text', to: 'log.message' },
    { from: 'log.then', to: 'ret.exec' },
    { from: 'fmt.text', to: 'notice.text' },
    { from: 'notice.blocks', to: 'ret.blocks' },
  ],
}
const types: Record<string, string> = { 'url.value': 'text', 'fmt.text': 'text' }

describe('making a function of cards', () => {
  it('moves them into a function and calls it where they stood', () => {
    const r = extractFunction(graph, '', ['fmt', 'log'], (n, p) => types[`${n}.${p}`])
    if ('why' in r) throw new Error(r.why)
    const f = r.graph.functions!.find((x) => x.name === r.name)!
    expect(r.name).toBe('fonction')
    expect(f.inputs).toEqual([{ name: 'url', type: 'text' }])
    expect(f.outputs).toEqual([{ name: 'text', type: 'text' }])
    expect(f.nodes.map((n) => n.id).sort()).toEqual(['entry', 'fmt', 'log', 'ret'])
    expect(f.links).toEqual(
      expect.arrayContaining([
        { from: 'entry.then', to: 'log.exec' },
        { from: 'entry.url', to: 'fmt.url' },
        { from: 'fmt.text', to: 'log.message' },
        { from: 'log.then', to: 'ret.exec' },
        { from: 'fmt.text', to: 'ret.text' },
      ]),
    )
    expect(r.graph.nodes.map((n) => n.id)).toEqual(['ev', 'url', 'notice', 'ret', 'call'])
    expect(r.graph.nodes.find((n) => n.id === 'call')).toMatchObject({ card: 'function.call', config: { function: 'fonction' } })
    expect(r.graph.links).toEqual(
      expect.arrayContaining([
        { from: 'ev.then', to: 'call.exec' },
        { from: 'call.then', to: 'ret.exec' },
        { from: 'url.value', to: 'call.url' },
        { from: 'call.text', to: 'notice.text' },
      ]),
    )
    expect(r.graph.links).toHaveLength(5)
  })

  it('refuses what a call cannot hold', () => {
    expect(extractFunction(graph, '', ['ev', 'log'], () => 'text')).toEqual({ why: 'starts' })
    expect(extractFunction(graph, '', ['url', 'fmt'], () => 'text')).toEqual({ why: 'no_exec' })
  })
})
