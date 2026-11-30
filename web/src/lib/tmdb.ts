/** A TMDB id, from the id itself or a themoviedb.org address (film or series); null otherwise. */
export function tmdbId(input: string): string | null {
  const s = input.trim()
  if (/^\d{1,10}$/.test(s)) return s
  const m = s.match(/themoviedb\.org\/(?:[a-z]{2}(?:-[A-Z]{2})?\/)?(?:movie|tv)\/(\d{1,10})/i)
  return m ? m[1] : null
}
