import { describe, expect, it } from 'vitest'
import { languageName, normLanguage, sameLanguage } from './languages'

describe('normLanguage', () => {
  it('brings ISO 639-1, 639-2/B and 639-2/T to one form', () => {
    for (const c of ['fr', 'fre', 'fra', 'FRE', 'fr-FR']) expect(normLanguage(c)).toBe('fr')
    for (const c of ['de', 'ger', 'deu']) expect(normLanguage(c)).toBe('de')
    for (const c of ['zh', 'chi', 'zho', 'zh-Hant']) expect(normLanguage(c)).toBe('zh')
    expect(normLanguage('eng')).toBe('en')
    expect(normLanguage('jpn')).toBe('ja')
  })

  it('drops the region: pt-BR finds por', () => {
    expect(sameLanguage('pt-BR', 'por')).toBe(true)
    expect(sameLanguage('fr', 'eng')).toBe(false)
  })

  it('keeps a 3-letter code it has no 2-letter form for', () => {
    expect(normLanguage('haw')).toBe('haw')
  })

  it('says untagged tracks are no language at all', () => {
    for (const c of [undefined, null, '', 'und', 'UND', 'mul', 'zxx', 'x']) expect(normLanguage(c)).toBeNull()
    expect(sameLanguage('und', 'und')).toBe(false)
  })
})

describe('languageName', () => {
  it('names a track language in the interface language, whatever its form', () => {
    expect(languageName('fre')).toBe('Français')
    expect(languageName('ger')).toBe('Allemand')
    expect(languageName('jpn', 'en')).toBe('Japanese')
    expect(languageName('und')).toBe('Langue inconnue')
  })
})
