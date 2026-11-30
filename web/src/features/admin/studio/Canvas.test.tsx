// @vitest-environment jsdom
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Canvas } from './Canvas'
import type { PendingLink } from './Canvas'
import type { Card, NodeInfo, Scope } from './model'

afterEach(cleanup)

const cards: Record<string, Card> = {
  'event.check': { kind: 'event.check', family: 'event', label: { fr: 'À la vérification', en: 'On check' }, event: true, exec_outputs: ['then'] },
  'ui.text': { kind: 'ui.text', family: 'interface', label: { fr: 'Paragraphe', en: 'Paragraph' }, pure: true },
  'date.now': { kind: 'date.now', family: 'data', label: { fr: 'Maintenant', en: 'Now' }, pure: true },
}
const infos: Record<string, NodeInfo> = {
  ev: { inputs: [], outputs: [], exec_outputs: ['then'], exec: false },
  txt: { inputs: [{ name: 'text', type: 'text' }], outputs: [{ name: 'blocks', type: 'blocks' }], exec_outputs: [], exec: false },
  now: { inputs: [], outputs: [{ name: 'date', type: 'date' }], exec_outputs: [], exec: false },
}
const scope: Scope = {
  nodes: [
    { id: 'ev', card: 'event.check', at: [0, 0] },
    { id: 'txt', card: 'ui.text', at: [300, 0], values: { text: 'Bonjour' } },
    { id: 'now', card: 'date.now', at: [0, 200] },
  ],
  links: [],
}

function setup(pending: PendingLink | null = null) {
  const on = { select: vi.fn(), pending: vi.fn(), connect: vi.fn(), unlink: vi.fn(), move: vi.fn(), remove: vi.fn(), add: vi.fn(), duplicate: vi.fn() }
  const r = render(
    <Canvas scope={scope} infos={infos} cards={cards} locale="fr" selected={null} pending={pending} current={null} values={{}}
      catalogue={Object.values(cards)} inFunction={false} docs={null} stops={new Set()} canPaste={false}
      onSelect={on.select} onPending={on.pending} onConnect={on.connect} onUnlink={on.unlink} onMove={on.move} onRemove={on.remove}
      onAdd={on.add} onDuplicate={on.duplicate} onCopy={vi.fn()} onPaste={vi.fn()} onDetach={vi.fn()} onToggleStop={vi.fn()} onComment={vi.fn()} onTidy={vi.fn()} onMoveMany={vi.fn()} onRemoveMany={vi.fn()} onDuplicateMany={vi.fn()} onEdit={vi.fn()} />,
  )
  return { ...r, on }
}

describe('canvas', () => {
  it('shows each card with its pins, named for a screen reader', () => {
    const { getByText, getByLabelText } = setup()
    expect(getByText('Paragraphe')).toBeTruthy()
    expect(getByLabelText('Entrée texte (texte) de Paragraphe')).toBeTruthy()
    expect(getByLabelText('Sortie date (date) de Maintenant')).toBeTruthy()
  })

  it('starts a link from an output, and lets only fitting inputs take it', () => {
    const first = setup()
    fireEvent.click(first.getByLabelText('Sortie date (date) de Maintenant'))
    expect(first.on.pending).toHaveBeenCalledWith({ from: 'now.date', type: 'date', exec: false })
    cleanup()
    const { getByLabelText, on } = setup({ from: 'now.date', type: 'date', exec: false })
    const input = getByLabelText('Entrée texte (texte) de Paragraphe') as HTMLButtonElement
    expect(input.disabled).toBe(true) // a date is not a text: convert it first
    cleanup()
    const t = setup({ from: 'ev.then', type: 'exec', exec: true })
    fireEvent.click(t.getByLabelText('Sortie d’exécution ensuite de À la vérification'))
    expect(t.on.pending).toHaveBeenCalledWith(null)
    expect(on.connect).not.toHaveBeenCalled()
  })

  it('moves a card with the arrows, and removes it with Delete', () => {
    const { getByText, on } = setup()
    const header = getByText('Paragraphe').closest('button')!
    fireEvent.keyDown(header, { key: 'ArrowDown' })
    expect(on.move).toHaveBeenCalledWith('txt', [300, 24])
    fireEvent.keyDown(header, { key: 'Delete' })
    expect(on.remove).toHaveBeenCalledWith('txt')
  })
})
