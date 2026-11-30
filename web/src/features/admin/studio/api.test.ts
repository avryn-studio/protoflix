import { describe, expect, it } from 'vitest'
import { idFromName } from './api'

describe('idFromName', () => {
  it('makes an id from a name, accents and signs gone', () => {
    expect(idFromName('Flux RSS à l’accueil')).toBe('flux_rss_a_l_accueil')
    expect(idFromName('  Météo du jour !  ')).toBe('meteo_du_jour')
    expect(idFromName('')).toBe('')
  })
})
