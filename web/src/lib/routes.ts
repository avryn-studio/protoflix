/* Addresses of the pages a title opens. */

/** The page address of a title. */
export const titlePath = (id: string) => `/titre/${id}`

/** The player for a title; for a series, a given episode (else where the viewer stands). */
export const playerPath = (id: string, season?: number, episode?: number) =>
  season && episode ? `/lecture/${id}?s=${season}&e=${episode}` : `/lecture/${id}`
