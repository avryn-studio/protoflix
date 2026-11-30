// @vitest-environment jsdom
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Canvas } from './Canvas'
import { ContextMenu } from './ContextMenu'
import { QuickAdd } from './QuickAdd'
import { takes } from './pins'
import type { Card, NodeInfo, Scope } from './model'

afterEach(cleanup)

const cards: Card[] = [
  { kind: 'event.check', family: 'event', label: { fr: 'À la vérification', en: 'On check' }, event: true, exec_outputs: ['then'] },
  { kind: 'text.upper', family: 'data', label: { fr: 'En majuscules', en: 'Upper case' }, pure: true, inputs: [{ name: 'text', type: 'text' }], outputs: [{ name: 'result', type: 'text' }] },
  { kind: 'date.now', family: 'data', label: { fr: 'Maintenant', en: 'Now' }, pure: true, outputs: [{ name: 'date', type: 'date' }] },
  { kind: 'log.write', family: 'log', label: { fr: 'Écrire au journal', en: 'Log' }, inputs: [{ name: 'message', type: 'text' }] },
]

describe('which cards take a wire', () => {
  it('offers, for an output, the cards with an input of its type; for an input, those that can feed it', () => {
    const text = { type: 'text', exec: false }
    expect(cards.filter((c) => takes(c, text)).map((c) => c.kind)).toEqual(['text.upper', 'log.write'])
    expect(cards.filter((c) => takes(c, { type: 'exec', exec: true })).map((c) => c.kind)).toEqual(['log.write'])
    expect(cards.filter((c) => takes(c, { type: 'date', exec: false, dir: 'in' })).map((c) => c.kind)).toEqual(['date.now'])
    expect(cards.filter((c) => takes(c, { type: 'exec', exec: true, dir: 'in' })).map((c) => c.kind)).toEqual(['event.check'])
  })
})

describe('quick search', () => {
  it('finds a card by its name, without accents, and adds it with Enter', () => {
    const pick = vi.fn()
    const { getByRole } = render(<QuickAdd at={{ x: 10, y: 10 }} cards={cards} locale="fr" inFunction={false} docs={null} onPick={pick} onClose={vi.fn()} />)
    const input = getByRole('combobox')
    fireEvent.change(input, { target: { value: 'ecrire' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(pick).toHaveBeenCalledWith(cards[3])
  })

  it('offers only what a dropped wire can go into', () => {
    const { getAllByRole, queryByText } = render(<QuickAdd at={{ x: 10, y: 10 }} cards={cards} locale="fr" inFunction={false} from={{ type: 'text', exec: false }} docs={null} onPick={vi.fn()} onClose={vi.fn()} />)
    const names = getAllByRole('option').map((o) => o.textContent)
    expect(names).toEqual(['En majuscules', 'Écrire au journal'])
    expect(queryByText('Cartes qui acceptent : texte')).toBeTruthy()
  })
})

describe('context menu', () => {
  it('acts and closes, and skips what is disabled', () => {
    const act = vi.fn()
    const close = vi.fn()
    const never = vi.fn()
    const { getByText } = render(
      <ContextMenu at={{ x: 5, y: 5 }} label="Carte" onClose={close} items={[{ label: 'Dupliquer', onSelect: act }, 'separator', { label: 'Retirer', disabled: true, onSelect: never }]} />,
    )
    fireEvent.click(getByText('Retirer'))
    expect(never).not.toHaveBeenCalled()
    fireEvent.click(getByText('Dupliquer'))
    expect(act).toHaveBeenCalled()
    expect(close).toHaveBeenCalled()
  })
})

describe('canvas', () => {
  const infos: Record<string, NodeInfo> = { up: { inputs: [{ name: 'text', type: 'text' }], outputs: [{ name: 'result', type: 'text' }], exec_outputs: [], exec: false } }
  const scope: Scope = { nodes: [{ id: 'up', card: 'text.upper', at: [0, 0] }], links: [] }
  const byKind = Object.fromEntries(cards.map((c) => [c.kind, c]))
  const props = {
    scope, infos, cards: byKind, catalogue: cards, inFunction: false, docs: null, locale: 'fr', selected: null, pending: null, stops: new Set<string>(),
    current: null, values: {}, canPaste: false, onSelect: vi.fn(), onPending: vi.fn(), onConnect: vi.fn(), onUnlink: vi.fn(), onMove: vi.fn(),
    onRemove: vi.fn(), onAdd: vi.fn(), onDuplicate: vi.fn(), onCopy: vi.fn(), onPaste: vi.fn(), onDetach: vi.fn(), onToggleStop: vi.fn(), onComment: vi.fn(), onTidy: vi.fn(), onMoveMany: vi.fn(), onRemoveMany: vi.fn(), onDuplicateMany: vi.fn(), onEdit: vi.fn(),
  }

  it('opens a card’s menu on right-click, and duplicates from it', () => {
    const onDuplicate = vi.fn()
    const { getByText } = render(<Canvas {...props} onDuplicate={onDuplicate} />)
    fireEvent.contextMenu(getByText('En majuscules'))
    fireEvent.click(getByText('Dupliquer'))
    expect(onDuplicate).toHaveBeenCalledWith('up')
  })

  it('duplicates the chosen card with Ctrl+D', () => {
    const onDuplicate = vi.fn()
    render(<Canvas {...props} selected="up" onDuplicate={onDuplicate} />)
    fireEvent.keyDown(window, { key: 'd', ctrlKey: true })
    expect(onDuplicate).toHaveBeenCalledWith('up')
  })

  it('says where to start on a blank page', () => {
    const { getByText } = render(<Canvas {...props} scope={{ nodes: [], links: [] }} />)
    expect(getByText('Choisir un point de départ')).toBeTruthy()
  })
})
