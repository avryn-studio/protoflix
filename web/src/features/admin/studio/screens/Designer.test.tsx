// @vitest-environment jsdom
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Designer } from './Designer'
import type { Manifest } from '../api'
import type { Screen, WidgetSpec } from '../model'

afterEach(cleanup)

const specs: WidgetSpec[] = [
  { kind: 'section', root: true, children: ['text', 'cards'], card: 'ui.section', label: { fr: 'Section', en: 'Section' }, props: [{ name: 'title', kind: 'text', label: { fr: 'Titre', en: 'Title' } }] },
  { kind: 'text', root: true, card: 'ui.text', label: { fr: 'Paragraphe', en: 'Paragraph' }, props: [{ name: 'text', kind: 'text', required: true, label: { fr: 'Texte', en: 'Text' } }] },
  { kind: 'cards', root: true, children: ['card'], card: 'ui.cards', label: { fr: 'Rangée de cartes', en: 'Row' }, props: [{ name: 'shape', kind: 'enum', required: true, enum: ['poster'], label: { fr: 'Forme', en: 'Shape' } }] },
  { kind: 'card', card: 'ui.card', label: { fr: 'Carte', en: 'Card' }, props: [{ name: 'title', kind: 'text', required: true, label: { fr: 'Titre', en: 'Title' } }] },
]

const manifest = { id: 'x.m', name: 'M', surfaces: [{ name: 'page', placement: 'nav', clients: { web: true }, audience: 'everyone', refresh_s: 0, label: { fr: 'Ma page', en: 'My page' }, icon: 'star' }] } as unknown as Manifest

function setup(screens: Record<string, Screen>) {
  const onChange = vi.fn()
  const r = render(
    <Designer
      manifest={manifest}
      graph={{ format: 1, nodes: [], links: [] }}
      settings={{}}
      onTakeOver={vi.fn()}
      onTry={vi.fn()}
      onManifest={vi.fn()}
      onRemoveScreen={vi.fn()}
      screens={screens}
      specs={specs}
      locale="fr"
      draft="x.m"
      assets={[]}
      inLogic={new Set()}
      logicFor={new Set()}
      handled={new Set()}
      leftOpen
      rightOpen
      onChange={onChange}
      onLogic={vi.fn()}
      onHandler={vi.fn()}
      assetUrl={(n) => n}
    />,
  )
  return { ...r, onChange }
}

describe('the screen designer', () => {
  it('draws a screen not drawn yet, starting with a section', () => {
    const { getByText, onChange } = setup({})
    fireEvent.click(getByText('Dessiner cet écran'))
    const screens = onChange.mock.calls[0][0] as Record<string, Screen>
    expect(screens.page.blocks[0].kind).toBe('section')
  })

  it('adds a block from the palette into the chosen section', () => {
    const { container, getByLabelText, onChange } = setup({ page: { blocks: [{ id: 's', kind: 'section', children: [] }] } })
    fireEvent.click(container.querySelector('[data-kind="section"]')!)
    fireEvent.click(getByLabelText('Rangée de cartes'))
    const screens = onChange.mock.calls.at(-1)![0] as Record<string, Screen>
    const added = screens.page.blocks[0].children![0]
    expect(added.kind).toBe('cards')
    expect(added.children?.[0].kind).toBe('card')
  })

  it('binds a property to a value of the screen', () => {
    const { getAllByText, getByLabelText, onChange } = setup({
      page: { values: [{ name: 'titre', type: 'text' }], blocks: [{ id: 't', kind: 'text', props: { text: 'x' } }] },
    })
    // The block in the hierarchy (the palette comes after it).
    fireEvent.click(getAllByText('Paragraphe')[0])
    fireEvent.click(getByLabelText('Lier à une valeur'))
    const screens = onChange.mock.calls.at(-1)![0] as Record<string, Screen>
    expect(screens.page.blocks[0].props?.text).toEqual({ bind: 'titre' })
  })
})
