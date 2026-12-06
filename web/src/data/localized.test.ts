import { afterAll, describe, expect, it } from 'vitest'
import { setLocale } from '../i18n'
import { categories, featured, notifications, resume, sessions } from './open/mock'
import { getTitle } from './open/titles'
import { history } from './open/history'
import { demoTv } from './open/tv'

/* The public demo says everything in the demo's language, never half of each (frontend.md §3.8). */
describe('the open demo in English', () => {
  afterAll(() => setLocale('fr'))

  it('follows the language it is read in', async () => {
    expect(featured[0].synopsis).toMatch(/^Une jeune femme/)
    expect(resume[1].subtitle).toBe('S1 · Ép. 2 · Gran Dillama')
    await setLocale('en')
    expect(featured[0].synopsis).toMatch(/^A young woman/)
    expect(featured.find((f) => f.id === 'm_caminandes')?.extent).toBe('1 season')
    expect(resume[1].subtitle).not.toMatch(/Ép/)
    expect(categories.map((c) => c.count)).toEqual(['4 movies', '1 series', '8 live channels', '12 albums'])
    expect(notifications.every((n) => !/Il y a|Hier/.test(n.time))).toBe(true)
    expect(sessions[2].subtitle).toBe(resume[1].subtitle)
    expect(history[0].device).toBe('This browser')
    expect(demoTv.channels.map((c) => c.name)).toContain('Cinema Club')
  })

  it('names languages and sizes in that language', async () => {
    await setLocale('en')
    const sintel = getTitle('m_sintel')!
    expect(sintel.file.audio).toEqual(['English · AC-3 5.1'])
    expect(sintel.file.subtitles).toContain('German')
    expect(sintel.file.subtitles).not.toContain('Allemand')
    expect(sintel.file.size).toBe('1.2 GB')
    expect(sintel.credits[0].role).toBe('Director')
  })

  it('keeps arrays usable as arrays', async () => {
    await setLocale('en')
    expect(Array.isArray(featured)).toBe(true)
    expect(featured.filter((f) => f.kind === 'series')).toHaveLength(1)
    expect([...featured].length).toBe(featured.length)
  })
})
