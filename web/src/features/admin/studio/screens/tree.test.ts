import { describe, expect, it } from 'vitest'
import { accepts, cloneWidget, find, insert, makeWidget, move, placeOf, remove, ROOT, withScreens } from './tree'
import type { Widget, WidgetSpec } from '../model'
import { emptyGraph } from '../model'

const specs: WidgetSpec[] = [
  { kind: 'section', root: true, children: ['text', 'cards'], card: 'ui.section', label: { fr: 'Section' }, props: [{ name: 'title', kind: 'text', label: { fr: 'Titre' } }] },
  { kind: 'text', root: true, card: 'ui.text', label: { fr: 'Paragraphe' }, props: [{ name: 'text', kind: 'text', required: true, label: { fr: 'Texte' } }] },
  { kind: 'cards', root: true, children: ['card'], card: 'ui.cards', label: { fr: 'Rangée' }, props: [{ name: 'shape', kind: 'enum', required: true, enum: ['poster', 'wide'], label: { fr: 'Forme' } }] },
  { kind: 'card', card: 'ui.card', label: { fr: 'Carte' }, props: [{ name: 'title', kind: 'text', required: true, label: { fr: 'Titre' } }] },
]

const tree: Widget[] = [
  { id: 's', kind: 'section', children: [{ id: 't', kind: 'text', props: { text: 'a' } }] },
  { id: 'u', kind: 'text', props: { text: 'b' } },
]

describe('the tree of a screen', () => {
  it('finds a widget and its place', () => {
    expect(find(tree, 't')?.kind).toBe('text')
    expect(placeOf(tree, 't')).toEqual({ parent: 's', index: 0 })
    expect(placeOf(tree, 'u')).toEqual({ parent: ROOT, index: 1 })
  })

  it('knows what a parent accepts', () => {
    expect(accepts(specs, tree, ROOT)).toEqual(['section', 'text', 'cards'])
    expect(accepts(specs, tree, 's')).toEqual(['text', 'cards'])
  })

  it('inserts, removes and moves, never into itself', () => {
    const w: Widget = { id: 'n', kind: 'text' }
    expect(insert(tree, w, { parent: 's', index: 1 })[0].children?.map((x) => x.id)).toEqual(['t', 'n'])
    expect(remove(tree, 't')[0].children).toEqual([])
    const moved = move(tree, 'u', { parent: 's', index: 0 })
    expect(moved.map((x) => x.id)).toEqual(['s'])
    expect(moved[0].children?.map((x) => x.id)).toEqual(['u', 't'])
    expect(move(tree, 's', { parent: 's', index: 0 })).toBe(tree)
    // Down in the same parent: the place counts before it is taken out.
    expect(move(tree, 's', { parent: ROOT, index: 2 }).map((x) => x.id)).toEqual(['u', 's'])
  })

  it('makes a widget ready to be seen, with its first child', () => {
    const w = makeWidget(specs, 'cards', tree, 'fr', 'page')
    expect(w.props).toEqual({ shape: 'poster' })
    expect(w.children?.[0].kind).toBe('card')
    expect(w.children?.[0].props).toEqual({ title: 'Titre' })
  })

  it('copies with new ids', () => {
    const c = cloneWidget(tree, tree[0])
    expect(c.id).not.toBe('s')
    expect(c.children?.[0].id).not.toBe('t')
  })

  it('makes the graph format 2 once a screen is drawn', () => {
    expect(withScreens(emptyGraph(), { page: { blocks: [] } }).format).toBe(2)
    const back = withScreens({ ...emptyGraph(), format: 2, screens: { page: { blocks: [] } } }, {})
    expect(back.format).toBe(1)
    expect(back.screens).toBeUndefined()
  })
})
