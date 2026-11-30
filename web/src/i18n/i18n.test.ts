import { afterEach, beforeAll, describe, expect, it } from 'vitest'
import { dictionary, loadLocale, formatBitrate, formatBytes, formatClock, formatDuration, formatLeft, formatRelative, formatRuntime, formatUptime, languageName, resolveLocale, setLocale, supported, t, typesetTitle } from '.'

afterEach(() => setLocale('fr'))
beforeAll(() => loadLocale('en'))

/** Intl puts narrow no-break spaces in French numbers: compared as plain spaces. */
const plain = (s: string) => s.replace(/[  ]/g, ' ')

describe('interface language', () => {
  it('shows the account’s language, else the server’s, else the browser’s', async () => {
    expect(resolveLocale('en-GB', 'fr')).toBe('en')
    expect(resolveLocale(null, 'en')).toBe('en')
    expect(resolveLocale('de', 'fr')).toBe('fr') // no German dictionary: the server's
    expect(supported('pt-BR')).toBeNull()
  })

  it('switches every text at once', async () => {
    expect(t.common.cancel).toBe('Annuler')
    await setLocale('en')
    expect(t.common.cancel).toBe('Cancel')
    // The console's text comes in its own chunk, with the rest.
    expect(t.server.modules.tabs.installed).toBe('Installed')
    expect(languageName('fre')).toBe('French')
    expect(languageName('und')).toBe('Unknown language')
  })

  it('ships no English text that is still the French one, beyond names and codes', async () => {
    const same: string[] = []
    const walk = (fr: unknown, en: unknown, path: string) => {
      if (typeof fr === 'string') {
        if (fr === en && /[a-zà-ÿ]{4,}/.test(fr) && /[éèêàùç’]| (le|la|les|des|du|de|un|une|et|à) /.test(fr)) same.push(path)
      } else if (fr && typeof fr === 'object') for (const k of Object.keys(fr)) walk((fr as never)[k], (en as never)[k], `${path}.${k}`)
    }
    walk(dictionary('fr'), dictionary('en'), 't')
    expect(same).toEqual([])
  })
})

describe('formatters', () => {
  it('say sizes and rates in the language shown', async () => {
    expect(plain(formatBytes(1_234_567_890))).toBe('1,2 Go')
    expect(plain(formatBytes(512))).toBe('512 o')
    expect(plain(formatBitrate(8_500_000))).toBe('8,5 Mb/s')
    await setLocale('en')
    expect(formatBytes(1_234_567_890)).toBe('1.2 GB')
  })

  it('say durations', async () => {
    expect(formatRuntime(112 * 60_000)).toBe('1 h 52 min')
    expect(formatRuntime(0)).toBe('')
    // One minute left is singular; the hours carry the plural.
    expect(formatLeft(1)).toBe('1 min restante')
    expect(formatLeft(116)).toBe('1 h 56 min restantes')
    expect(formatDuration(42_000)).toBe('42 s')
    expect(formatDuration(185_000)).toBe('3 min 05 s')
    expect(formatUptime(3 * 86_400_000 + 4 * 3_600_000)).toBe('3 j 4 h')
    expect(formatClock(3723)).toBe('1:02:03')
    await setLocale('en')
    expect(formatRuntime(112 * 60_000)).toBe('1h 52m')
  })

  it('say how long ago', async () => {
    expect(formatRelative(null)).toBe('jamais')
    expect(formatRelative(Date.now() - 10_000)).toBe('à l’instant')
    expect(formatRelative(Date.now() - 3 * 60_000)).toBe('il y a 3 minutes')
    expect(formatRelative(Date.now() - 86_400_000)).toBe('hier')
    await setLocale('en')
    expect(formatRelative(Date.now() - 86_400_000)).toBe('yesterday')
  })
})

describe('typesetTitle', () => {
  it('keeps « : » with the word before it, with a narrow no-break space', () => {
    expect(typesetTitle('Les Parfait(s) : Arnaques en Famille')).toBe('Les Parfait(s) : Arnaques en Famille')
    expect(typesetTitle('« Bonjour » ?')).toBe('« Bonjour » ?')
  })
  it('leaves a title written without the space alone', () => {
    expect(typesetTitle('Mission: Impossible')).toBe('Mission: Impossible')
  })
})
