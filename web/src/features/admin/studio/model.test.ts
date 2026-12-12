import { describe, expect, it } from 'vitest'
import { addNode, assetNameOf, assignable, connect, history, push, redo, removeNodes, search, undo, withScope, emptyGraph } from './model'
import type { Card } from './model'

const text: Card = { kind: 'ui.text', family: 'interface', label: { fr: 'Paragraphe', en: 'Paragraph' }, pure: true, inputs: [{ name: 'text', type: 'text' }], outputs: [{ name: 'blocks', type: 'blocks' }] }

describe('types', () => {
  it('follows the server: secrets only into secrets, text into a secret', () => {
    expect(assignable('text', 'text')).toBe(true)
    expect(assignable('text', 'secret')).toBe(true)
    expect(assignable('secret', 'text')).toBe(false)
    expect(assignable('secret', 'any')).toBe(false)
    expect(assignable('number', 'any')).toBe(true)
    expect(assignable('date', 'text')).toBe(false)
    expect(assignable('list<record>', 'list<any>')).toBe(true)
    expect(assignable('list<record>', 'list<T>')).toBe(true)
    expect(assignable('list<text>', 'list<number>')).toBe(false)
    expect(assignable('exec', 'text')).toBe(false)
  })
})

describe('edits', () => {
  it('adds cards with ids of their own, links an input once, drops a value it replaces', () => {
    let s = emptyGraph()
    const a = addNode(s, text, [0, 0])
    const b = addNode(a.scope, text, [10, 0])
    expect([a.id, b.id]).toEqual(['text', 'text_2'])
    s = { ...emptyGraph(), ...b.scope }
    s.nodes[1].values = { text: 'littéral' }
    let linked = connect(s, 'x.out', 'text_2.text', false)
    linked = connect(linked, 'y.out', 'text_2.text', false)
    expect(linked.links).toEqual([{ from: 'y.out', to: 'text_2.text' }])
    expect(linked.nodes[1].values).toBeUndefined()
    // An execution output leads to one card.
    let ex = connect(s, 'ev.then', 'text.exec', true)
    ex = connect(ex, 'ev.then', 'text_2.exec', true)
    expect(ex.links).toEqual([{ from: 'ev.then', to: 'text_2.exec' }])
    expect(removeNodes(ex, new Set(['text_2'])).links).toEqual([])
  })

  it('edits a function without touching the main graph', () => {
    const g = { ...emptyGraph(), functions: [{ name: 'f', nodes: [], links: [] }] }
    const out = withScope(g, 'f', (s) => addNode(s, text, [0, 0]).scope)
    expect(out.nodes).toEqual([])
    expect(out.functions![0].nodes.map((n) => n.id)).toEqual(['text'])
  })

  it('undoes and redoes', () => {
    let h = history(1)
    h = push(h, 2)
    h = push(h, 3)
    h = undo(undo(h))
    expect(h.present).toBe(1)
    h = redo(h)
    expect(h.present).toBe(2)
    h = push(h, 4)
    expect(h.future).toEqual([])
  })

  it('finds cards in the language of the person', () => {
    expect(search([text], 'paragraph', 'en')).toHaveLength(1)
    expect(search([text], 'paragraphe', 'fr')).toHaveLength(1)
    expect(search([text], 'ui.text', 'fr')).toHaveLength(1)
    expect(search([text], 'requête', 'fr')).toHaveLength(0)
    // What a card is for finds it too, without accents; its name comes first.
    const part: Card = { kind: 'list.slice', family: 'data', label: { fr: 'Prendre une partie', en: 'Take a part' } }
    const docs = { 'list.slice': { what: 'Prend une partie d’une liste.', when: 'Pour limiter une liste aux premiers résultats.' } }
    expect(search([text, part], 'limiter', 'fr', docs)).toEqual([part])
    expect(search([text, part], 'resultats', 'fr', docs)).toEqual([part])
  })
})

describe('images', () => {
  it('names a file as a module may use it', () => {
    expect(assetNameOf('Mon Logo Été.PNG')).toBe('mon-logo-ete.png')
    expect(assetNameOf('photo.jpeg')).toBe('photo.jpg')
    expect(assetNameOf('../../x.webp')).toBe('x.webp')
    expect(assetNameOf('.png')).toBe('image.png')
  })
})

describe('several cards together', () => {
  it('duplicates them with the links between them, not those to others', async () => {
    const { duplicateMany } = await import('./model')
    const s = {
      nodes: [
        { id: 'a', card: 'x.a', at: [0, 0] as [number, number] },
        { id: 'b', card: 'x.b', at: [100, 0] as [number, number] },
        { id: 'c', card: 'x.c', at: [200, 0] as [number, number] },
      ],
      links: [
        { from: 'a.out', to: 'b.in' },
        { from: 'b.out', to: 'c.in' },
      ],
    }
    const d = duplicateMany(s, ['a', 'b'])
    expect(d.nodes).toHaveLength(5)
    expect(d.links).toHaveLength(3)
    expect(d.links[2]).toEqual({ from: 'a_2.out', to: 'b_2.in' })
  })
})
