import { describe, expect, it } from 'vitest'
import type { Graph, WidgetSpec } from '../model'
import { takeOver } from './fromLogic'

const p = (name: string, kind = 'text') => ({ name, kind, label: { fr: name, en: name } })
const specs: WidgetSpec[] = [
  { kind: 'list', root: true, children: ['row'], card: 'ui.list', label: { fr: 'Liste', en: 'List' }, props: [] },
  { kind: 'row', card: 'ui.row', label: { fr: 'Ligne', en: 'Row' }, props: [p('title'), p('detail'), p('value'), p('id'), p('action', 'action')] },
  { kind: 'actions', root: true, children: ['button'], card: 'ui.actions', label: { fr: 'Boutons', en: 'Buttons' }, props: [] },
  { kind: 'button', card: 'ui.button', label: { fr: 'Bouton', en: 'Button' }, props: [p('label'), p('action', 'action'), p('icon', 'enum')] },
  { kind: 'notice', root: true, card: 'ui.notice', label: { fr: 'Avertissement', en: 'Notice' }, props: [p('text'), p('tone', 'enum')] },
]

// The RSS example's page: a loop fills « cards » with rows, a button reads it again, the feed's title on top.
const graph: Graph = {
  format: 1,
  nodes: [
    { id: 'ev', card: 'event.surface_render', config: { surface: 'page' } },
    { id: 'load', card: 'function.call', config: { function: 'fetch_feed' } },
    { id: 'each', card: 'flow.for_each' },
    { id: 'row', card: 'ui.row', values: { value: 'hier' } },
    { id: 'more', card: 'list.append' },
    { id: 'keep', card: 'var.set', config: { name: 'cards' } },
    { id: 'reload', card: 'ui.action_invoke', config: { action: 'reload' } },
    { id: 'b', card: 'ui.button', config: { icon: 'refresh-cw' }, values: { label: { fr: 'Relire', en: 'Reload' } } },
    { id: 'buttons', card: 'list.make', config: { count: 1 } },
    { id: 'actions', card: 'ui.actions' },
    { id: 'cards', card: 'var.get', config: { name: 'cards' } },
    { id: 'list', card: 'ui.list' },
    { id: 'join', card: 'ui.join', config: { count: 2 } },
    { id: 'ret', card: 'return.page', at: [900, 0] },
    { id: 'broken', card: 'ui.notice', values: { text: 'Le flux ne répond pas.' } },
    { id: 'ret_broken', card: 'return.page' },
  ],
  links: [
    { from: 'ev.then', to: 'load.exec' },
    { from: 'load.then', to: 'each.exec' },
    { from: 'each.body', to: 'keep.exec' },
    { from: 'each.done', to: 'ret.exec' },
    { from: 'load.items', to: 'each.list' },
    { from: 'each.item', to: 'row.title' },
    { from: 'cards.value', to: 'more.list' },
    { from: 'row.row', to: 'more.item' },
    { from: 'more.list', to: 'keep.value' },
    { from: 'reload.action', to: 'b.action' },
    { from: 'b.button', to: 'buttons.item_1' },
    { from: 'buttons.list', to: 'actions.buttons' },
    { from: 'cards.value', to: 'list.rows' },
    { from: 'actions.blocks', to: 'join.blocks_1' },
    { from: 'list.blocks', to: 'join.blocks_2' },
    { from: 'join.blocks', to: 'ret.blocks' },
    { from: 'load.title', to: 'ret.title' },
    { from: 'load.failed', to: 'ret_broken.exec' },
    { from: 'broken.blocks', to: 'ret_broken.blocks' },
  ],
}
const types: Record<string, string> = { 'load.title': 'text', 'cards.value': 'list<record>' }

describe('taking a screen over from the logic', () => {
  const r = takeOver(graph, 'page', specs, (n, pin) => types[`${n}.${pin}`])
  if ('why' in r) throw new Error(r.why)
  const screen = r.graph.screens!.page

  it('keeps the blocks, written texts written, computed ones as values', () => {
    expect(screen.title).toEqual({ bind: 'titre' })
    expect(screen.values).toEqual([
      { name: 'titre', type: 'text' },
      { name: 'cards', type: 'list<record>' },
      { name: 'autre_fin', type: 'bool' },
      { name: 'probleme', type: 'bool' },
    ])
    // The warning, shown at its ending; the page's blocks, hidden then.
    const [warning, main] = screen.blocks
    expect(warning).toMatchObject({ kind: 'notice', visible: { bind: 'probleme' }, props: { text: 'Le flux ne répond pas.' } })
    expect(main).toMatchObject({ kind: 'section', visible: { bind: 'autre_fin', not: true } })
    const [actions, list] = main.children!
    expect(actions.kind).toBe('actions')
    expect(actions.children![0].props).toEqual({ label: { fr: 'Relire', en: 'Reload' }, action: { invoke: 'reload' }, icon: 'refresh-cw' })
    expect(list.kind).toBe('list')
    const row = list.children![0]
    expect(row.repeat).toEqual({ over: 'cards', as: 'ligne' })
    expect(row.props).toEqual({ title: { bind: 'ligne.title' }, value: 'hier' })
  })

  it('gives the values from where the page took them, and its mark from each other ending', () => {
    const ids = r.graph.nodes.map((n) => n.id)
    expect(ids).toContain('screen_values')
    expect(ids).not.toContain('ret')
    for (const gone of ['join', 'list', 'actions', 'buttons', 'b', 'reload', 'ret_broken', 'broken']) expect(ids).not.toContain(gone)
    // The row still makes the list's elements.
    for (const kept of ['row', 'more', 'keep', 'cards']) expect(ids).toContain(kept)
    expect(r.graph.links).toContainEqual({ from: 'load.failed', to: 'screen_values_2.exec' })
    expect(r.graph.nodes.find((n) => n.id === 'screen_values_2')).toMatchObject({ card: 'return.screen', values: { probleme: true, autre_fin: true } })
    expect(r.graph.links).toContainEqual({ from: 'each.done', to: 'screen_values.exec' })
    expect(r.graph.links).toContainEqual({ from: 'load.title', to: 'screen_values.titre' })
    expect(r.graph.links).toContainEqual({ from: 'cards.value', to: 'screen_values.cards' })
    expect(r.graph.nodes.find((n) => n.id === 'screen_values')).toMatchObject({ card: 'return.screen', config: { surface: 'page' }, at: [900, 0] })
  })

  it('takes the ending that shows data, not the warning nor the empty state', () => {
    const row: Graph = {
      format: 1,
      nodes: [
        { id: 'ev', card: 'event.surface_render', config: { surface: 'row' } },
        { id: 'try', card: 'flow.try' },
        { id: 'if_none', card: 'flow.if' },
        { id: 'broken', card: 'ui.notice', values: { text: 'Le flux ne répond pas.' } },
        { id: 'ret_broken', card: 'return.page' },
        { id: 'empty', card: 'ui.notice', values: { text: 'Aucun article' } },
        { id: 'ret_empty', card: 'return.page' },
        { id: 'cards', card: 'var.get', config: { name: 'cards' } },
        { id: 'list', card: 'ui.list' },
        { id: 'ret_row', card: 'return.page' },
      ],
      links: [
        { from: 'ev.then', to: 'try.exec' },
        { from: 'try.catch', to: 'ret_broken.exec' },
        { from: 'try.body', to: 'if_none.exec' },
        { from: 'if_none.true', to: 'ret_empty.exec' },
        { from: 'if_none.false', to: 'ret_row.exec' },
        { from: 'broken.blocks', to: 'ret_broken.blocks' },
        { from: 'empty.blocks', to: 'ret_empty.blocks' },
        { from: 'cards.value', to: 'list.rows' },
        { from: 'list.blocks', to: 'ret_row.blocks' },
      ],
    }
    const t = takeOver(row, 'row', specs, (n, pin) => types[`${n}.${pin}`])
    if ('why' in t) throw new Error(t.why)
    const blocks = t.graph.screens!.row.blocks
    // The data's page is the screen; the two other endings show above it, each under its mark.
    expect(blocks.map((w) => w.kind)).toEqual(['notice', 'notice', 'section'])
    expect(blocks[2].children!.map((w) => w.kind)).toEqual(['list'])
    expect(blocks.slice(0, 2).every((w) => !!w.visible?.bind && !w.visible.not)).toBe(true)
    expect(t.graph.nodes.filter((n) => n.card === 'return.screen')).toHaveLength(3)
  })

  it('turns a choice between two blocks into two blocks shown under a condition', () => {
    const g: Graph = {
      format: 1,
      nodes: [
        { id: 'ev', card: 'event.surface_render', config: { surface: 'page' } },
        { id: 'none', card: 'value.is_empty' },
        { id: 'empty', card: 'ui.notice', values: { text: 'Aucune note' } },
        { id: 'cards', card: 'var.get', config: { name: 'cards' } },
        { id: 'list', card: 'ui.list' },
        { id: 'pick', card: 'value.select' },
        { id: 'ret', card: 'return.page' },
      ],
      links: [
        { from: 'ev.then', to: 'ret.exec' },
        { from: 'cards.value', to: 'none.value' },
        { from: 'none.result', to: 'pick.condition' },
        { from: 'empty.blocks', to: 'pick.if_true' },
        { from: 'cards.value', to: 'list.rows' },
        { from: 'list.blocks', to: 'pick.if_false' },
        { from: 'pick.value', to: 'ret.blocks' },
      ],
    }
    const t = takeOver(g, 'page', specs, (n, pin) => (n === 'none' && pin === 'result' ? 'bool' : types[`${n}.${pin}`]))
    if ('why' in t) throw new Error(t.why)
    const blocks = t.graph.screens!.page.blocks
    expect(blocks.map((w) => [w.kind, w.visible])).toEqual([
      ['notice', { bind: 'condition' }],
      ['list', { bind: 'condition', not: true }],
    ])
    expect(t.graph.links).toContainEqual({ from: 'none.result', to: 'screen_values.condition' })
    expect(t.graph.nodes.map((n) => n.id)).not.toContain('pick')
  })

  it('says why when there is nothing to take', () => {
    expect(takeOver(graph, 'row', specs, () => undefined)).toEqual({ why: 'no_logic' })
  })
})
