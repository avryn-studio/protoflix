import { describe, expect, it } from 'vitest'
import { drawable, idempotencyKey, MAX_DEPTH, paramsOf, patched, surfacePath, surfaceQuery } from './surfaces'
import type { Block, LivePatches, SurfacePage } from './types'

// The examples the server, the site and the TV share (api/surfaces/examples).
const examples = import.meta.glob('../../../../api/surfaces/examples/*.json', { eager: true, import: 'default' })
const example = (name: string) => examples[`../../../../api/surfaces/examples/${name}`] as SurfacePage

describe('module surfaces', () => {
  it('makes action keys without crypto.randomUUID, absent from plain http pages', () => {
    const a = idempotencyKey()
    expect(a).toMatch(/^[0-9a-f]{32}$/)
    expect(idempotencyKey()).not.toBe(a)
  })

  it('draws the blocks of version 2, and leaves out what is for the TV', () => {
    const page = example('downloads-v2.json')
    const types = drawable(page.blocks).map((d) => (d.kind === 'block' ? d.block.type : 'update'))
    expect(types).toEqual(['header', 'tabs', 'input', 'input', 'feature', 'chart', 'section', 'section'])
    const search = drawable(example('search.json').blocks).map((d) => (d.kind === 'block' ? d.block.type : 'update'))
    expect(search).toEqual(['header', 'search', 'tabs', 'list', 'text'])
  })

  it('applies the direct to live elements only, by id', () => {
    const live = new Map((examples['../../../../api/surfaces/examples/live.json'] as LivePatches).patches.map((p) => [p.id, p]))
    const row = { id: 'dwn_01JD8XQ3R5V7W9Y1Z3A5C7E9G8', title: 'Lost.S01.1080p', progress: 0.1, progress_label: '10 %', live: true }
    expect(patched(row, live)).toMatchObject({ title: 'Lost.S01.1080p', progress: 0.12, progress_label: '12 %', detail: 'Téléchargement' })
    // Not marked live: as the page said.
    expect(patched({ ...row, live: false }, live).progress).toBe(0.1)
    expect(patched({ id: 'st_rate', label: 'Débit', value: '18,4 Mo/s', live: true }, live).value).toBe('19,0 Mo/s')
  })

  it('draws the blocks of version 1, skips a later one, and asks for an update when it is essential', () => {
    const page = example('downloads-queue.json')
    const drawn = drawable(page.blocks)
    expect(drawn.filter((d) => d.kind === 'block').map((d) => (d.kind === 'block' ? d.block.type : ''))).toEqual(['stats', 'actions', 'section', 'section'])
    // « hologram » (unknown here) is skipped; « timeline » (unknown, essential) says to update.
    expect(drawn.filter((d) => d.kind === 'update')).toHaveLength(1)
  })

  it('draws every block of the shared examples', () => {
    for (const name of ['form.json', 'title-and-player.json']) {
      const types = drawable(example(name).blocks).map((d) => (d.kind === 'block' ? d.block.type : 'update'))
      expect(types).not.toContain('update')
      expect(types.length).toBe(example(name).blocks.length)
    }
  })

  it('stops at the depth the contract allows', () => {
    let deep: Block = { type: 'text', text: 'au fond' }
    for (let i = 0; i < MAX_DEPTH + 2; i++) deep = { type: 'section', title: `n${i}`, blocks: [deep] }
    expect(drawable([deep], MAX_DEPTH + 1)).toEqual([])
    expect(drawable([deep], 1)).toHaveLength(1)
  })

  it('asks a surface with its parameters as p.*, in a stable order, and its context', () => {
    expect(surfaceQuery({ scope: 'all', a: '1' }, { item_id: 'itm_1', position_ms: 3720000 })).toBe('client=web&blocks=2&p.a=1&p.scope=all&item_id=itm_1&position_ms=3720000')
    expect(surfacePath('exemple.surfaces', 'detail', { id: '42' })).toBe('/m/exemple.surfaces/detail?p.id=42')
    expect(paramsOf(new URLSearchParams('p.id=42&other=x'))).toEqual({ id: '42' })
  })
})
