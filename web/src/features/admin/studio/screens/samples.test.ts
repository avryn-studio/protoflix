import { describe, expect, it } from 'vitest'
import { makeSamples, readSample } from './samples'
import type { Screen } from '../model'

const screen: Screen = {
  values: [
    { name: 'articles', type: 'list<record>' },
    { name: 'titre', type: 'text' },
    { name: 'compte', type: 'number' },
  ],
  blocks: [
    {
      id: 'c',
      kind: 'cards',
      children: [{ id: 'k', kind: 'card', repeat: { over: 'articles', as: 'article' }, props: { title: { bind: 'article.title' }, subtitle: { bind: 'article.summary' } } }],
    },
  ],
}

describe('example values', () => {
  it('makes three records with the fields the blocks read', () => {
    const s = makeSamples(screen)
    const list = s.articles as Record<string, unknown>[]
    expect(list).toHaveLength(3)
    expect(list[0]).toEqual({ title: 'Title 1', summary: 'Summary 1' })
    expect(s.titre).toBe('Titre')
    expect(typeof s.compte).toBe('number')
  })

  it('keeps what the author wrote', () => {
    expect(makeSamples(screen, { titre: 'Mes nouvelles' }).titre).toBe('Mes nouvelles')
  })

  it('reads a value or a field of it', () => {
    expect(readSample('article.title', { article: { title: 'x' } })).toBe('x')
    expect(readSample('titre', { titre: 'y' })).toBe('y')
    expect(readSample('nope.x', {})).toBeUndefined()
  })
})
