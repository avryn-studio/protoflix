import { afterEach, beforeAll, describe, expect, it } from 'vitest'
import { loadLocale, setLocale } from '../i18n'
import type { Module } from './catalog'
import { noticeText, translateModule } from './moduleText'
import go from '../../../server/internal/llm/config.go?raw'
import en from '../i18n/en/serverModules'

beforeAll(() => loadLocale('en'))
afterEach(() => setLocale('fr'))

const tmdb = {
  id: 'metadata.tmdb',
  name: 'TMDB (films et séries)',
  description: 'Complète les films…',
  settings: [
    { key: 'language', label: 'Langue des fiches', help: 'Titres…', type: 'choice' },
    { key: 'new_field', label: 'Nouveau réglage', type: 'bool' },
  ],
} as unknown as Module

describe('notices of a module', () => {
  it('warn of the risk and of who is responsible, with the reason', () => {
    // A reason the interface knows is said in its language; another is kept as the server gave it.
    const text = noticeText({ code: 'no_confinement', detail: 'this kernel was built without Landlock' })
    expect(text).toContain('n’a pas Landlock')
    expect(text).toContain('responsable')
    expect(noticeText({ code: 'no_confinement', detail: 'seccomp missing' })).toContain('seccomp missing')
  })
  it('say when modules have no cgroup of their own (audit V1, 5.2)', () => {
    expect(noticeText({ code: 'no_limits', detail: 'the server is in the root cgroup' })).toContain('priorité basse')
  })
  it('show an unknown code rather than hide what may be a risk', () => {
    expect(noticeText({ code: 'something_new', detail: 'why' })).toContain('something_new')
  })
})

describe('server modules in the interface’s language', () => {
  it('name the module and its settings from their ids', async () => {
    await setLocale('en')
    const m = translateModule(tmdb)
    expect(m.name).toBe('TMDB (movies and series)')
    expect(m.settings[0]).toMatchObject({ key: 'language', label: 'Details language' })
  })

  it('name the AI translation, its choices and where its lines go', async () => {
    await setLocale('en')
    const m = translateModule({
      id: 'subtitles.ai',
      name: 'Traduction des sous-titres par IA',
      description: 'Traduit…',
      settings: [{ key: 'provider', label: 'Fournisseur', type: 'choice', choices: [{ value: 'compatible', label: 'IA locale ou compatible OpenAI' }] }],
      capabilities: { network: [{ host: "l'adresse que vous donnez", why: 'Avec une autre IA…' }] },
    } as unknown as Module)
    expect(m.name).toBe('AI subtitle translation')
    expect(m.settings[0].choices?.[0].label).toBe('Local AI, or OpenAI-compatible')
    expect(m.capabilities?.network?.[0].host).toBe('the address you give')
  })

  it('say in English everything the AI translation may lack or be refused', async () => {
    await setLocale('en')
    const said = [...go.matchAll(/(?:Missing = |return nil, |return )"([^"]+)"/g)].map((m) => m[1]).filter((s) => s.includes(' '))
    expect(said.length).toBeGreaterThan(10)
    const known = en.moduleTexts['subtitles.ai'].details!
    expect(said.filter((s) => !known[s])).toEqual([])
    const m = translateModule({ id: 'subtitles.ai', name: '', description: '', settings: [], state_detail: 'Il manque la clé API Claude' } as unknown as Module)
    expect(m.state_detail).toBe('The Claude API key is missing')
    expect(translateModule({ id: 'books.translate', name: '', description: '', settings: [], state_detail: 'Il manque la clé API Claude' } as unknown as Module).state_detail).toBe('The Claude API key is missing')
  })

  it('keep the server’s text for what is not known here', async () => {
    await setLocale('en')
    expect(translateModule(tmdb).settings[1].label).toBe('Nouveau réglage')
    const other = { ...tmdb, id: 'future.module' } as Module
    expect(translateModule(other)).toBe(other)
  })
})
