// @vitest-environment jsdom
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Inspector } from './Inspector'
import { ModuleSummary } from './ModuleSummary'
import type { Manifest } from './api'
import type { Card, Scope } from './model'

afterEach(cleanup)

const cards: Record<string, Card> = {
  'event.surface_render': { kind: 'event.surface_render', family: 'event', label: { fr: 'À l’affichage d’une surface', en: 'On a surface shown' }, event: true, exec_outputs: ['then'] },
  'http.request': {
    kind: 'http.request',
    family: 'network',
    label: { fr: 'Requête HTTP', en: 'HTTP request' },
    config: [{ name: 'method', kind: 'enum', required: true, enum: ['GET', 'POST'] }],
    exec_outputs: ['then'],
  },
}
const scope: Scope = {
  nodes: [
    { id: 'show', card: 'event.surface_render', config: { surface: 'page' } },
    { id: 'get', card: 'http.request', config: { method: 'GET' } },
  ],
  links: [{ from: 'show.then', to: 'get.exec' }],
}
const manifest = {
  id: 'x.feed',
  name: 'Flux',
  settings: [{ key: 'feed_url', label: 'Adresse du flux', type: 'text' }],
  surfaces: [{ name: 'page', placement: 'nav', clients: { web: true }, audience: 'everyone', refresh_s: 0, label: { fr: 'Actualités', en: 'News' }, icon: 'list' }],
  capabilities: { network_configured: { setting: 'feed_url', why: 'lire le flux' } },
} as Manifest

describe('the module at a glance', () => {
  it('lists where it starts, leads to it, and says what it reaches and asks', () => {
    const go = vi.fn()
    const { getByText } = render(<ModuleSummary scope={scope} cards={cards} manifest={manifest} check={null} problems={0} locale="fr" onGo={go} />)
    // By screen: its name, and what makes it start.
    expect(getByText('Actualités')).toBeTruthy()
    fireEvent.click(getByText('À l’affichage'))
    expect(go).toHaveBeenCalledWith('show')
    expect(getByText('L’adresse choisie dans le réglage « Adresse du flux »')).toBeTruthy()
    expect(getByText('Adresse du flux')).toBeTruthy()
  })
})

describe('the inspector', () => {
  it('names the settings in French, and stops or removes the card', () => {
    const onStop = vi.fn()
    const onRemove = vi.fn()
    const { getByText, getByRole } = render(
      <Inspector
        node={scope.nodes[1]}
        info={{ inputs: [], outputs: [], exec_outputs: ['then'], exec: true }}
        card={cards['http.request']}
        scope={scope}
        locale="fr"
        onChange={vi.fn()}
        onRemove={onRemove}
        onUnlink={vi.fn()}
        assets={[]}
        titleOf={(id) => id}
        stop={false}
        onStop={onStop}
      />,
    )
    expect(getByText('méthode *')).toBeTruthy()
    fireEvent.click(getByRole('switch'))
    expect(onStop).toHaveBeenCalledWith(true)
    fireEvent.click(getByText('Retirer la carte'))
    expect(onRemove).toHaveBeenCalled()
  })
})
