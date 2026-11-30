import { describe, expect, it } from 'vitest'
import { t } from '../../i18n'
import { iconOf } from './icons'
import { imitates, menuIcon, menuLabel, originOf, originText, ownLabels, readsAs } from './origin'
import type { SurfaceSummary } from './types'

const ts = t.catalog.surfaces
const summary = (o: Partial<SurfaceSummary>): SurfaceSummary => ({ module: 'exemple', name: 'page', placement: 'nav', label: 'Exemple', refresh_s: 0, ...o })

describe('whose a module’s screen is (audit V1, 5.3)', () => {
  it('names the module, and its source when not official', () => {
    expect(originText(originOf('exemple', [summary({ module_name: 'Exemple', module_source: 'official' })]))).toBe(ts.fromModule('Exemple'))
    expect(originText(originOf('exemple', [summary({ module_name: 'Exemple', module_source: 'Dépôt de Léa' })]))).toBe(ts.fromUnofficial('Exemple', 'Dépôt de Léa'))
  })

  it('falls back on the id when the server does not say', () => {
    expect(originOf('exemple', [summary({})])).toEqual({ name: 'exemple' })
    expect(originOf('ailleurs', [])).toEqual({ name: 'ailleurs' })
  })

  it('reads a label without accents, case, spacing or look-alike letters', () => {
    expect(readsAs('  Téléchargements ')).toBe('telechargements')
    // A Cyrillic С and о.
    expect(readsAs('Соmpte')).toBe('compte')
    expect(readsAs('C-o m p t e')).toBe('compte')
  })

  it('refuses a menu entry that takes the site’s own name, or the product’s', () => {
    const own = ownLabels()
    expect(imitates(t.shell.nav.account, own)).toBe(true)
    expect(imitates(t.shell.nav.downloads.toUpperCase(), own)).toBe(true)
    expect(imitates('Compte ProtoFlix', own)).toBe(true)
    expect(imitates('Ma radio', own)).toBe(false)
    // An official module is read before it is published.
    expect(imitates(t.shell.nav.downloads, own, 'official')).toBe(false)
  })

  it('shows such an entry under the module’s name instead', () => {
    expect(menuLabel(summary({ label: t.shell.nav.account, module_name: 'Radio', module_source: 'Dépôt de Léa' }))).toBe(ts.fromModule('Radio'))
    expect(menuLabel(summary({ label: 'Ma radio' }))).toBe('Ma radio')
  })

  it('gives such an entry, or one with the site’s marks, the neutral icon', () => {
    expect(menuIcon(summary({ label: t.shell.nav.account, icon: 'star' }))).toBe(iconOf())
    expect(menuIcon(summary({ label: 'Ma radio', icon: 'settings' }))).toBe(iconOf())
    expect(menuIcon(summary({ label: 'Ma radio', icon: 'radio' }))).toBe(iconOf('radio'))
    expect(menuIcon(summary({ label: 'Réglages', icon: 'settings', module_source: 'official' }))).toBe(iconOf('settings'))
  })
})
