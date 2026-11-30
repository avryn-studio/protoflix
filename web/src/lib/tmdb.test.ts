import { describe, expect, it } from 'vitest'
import { tmdbId } from './tmdb'

describe('tmdbId', () => {
  it('reads an id, or a film or series address', () => {
    expect(tmdbId(' 603 ')).toBe('603')
    expect(tmdbId('https://www.themoviedb.org/movie/603-the-matrix')).toBe('603')
    expect(tmdbId('https://www.themoviedb.org/tv/1399-game-of-thrones?language=fr')).toBe('1399')
  })

  it('refuses anything else', () => {
    expect(tmdbId('')).toBeNull()
    expect(tmdbId('Matrix')).toBeNull()
    expect(tmdbId('https://www.imdb.com/title/tt0133093/')).toBeNull()
  })
})
