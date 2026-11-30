/** Where a person's and a saga's works are shown (server ids, opaque). */
export const personPath = (id: string) => `/personne/${encodeURIComponent(id)}`
export const sagaPath = (id: string) => `/saga/${encodeURIComponent(id)}`

/** « Denis Villeneuve » → « DV »: the mark drawn when a person has no photo. */
export const initials = (name: string) =>
  name
    .split(/[\s-]+/)
    .filter(Boolean)
    .map((w) => w[0])
    .slice(0, 2)
    .join('')
    .toUpperCase()
