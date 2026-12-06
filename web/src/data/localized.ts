import { textLocale, type Locale } from '../i18n'

/*
 * Demo data in the interface's language (frontend.md §3.8). The demo's
 * catalogue, accounts and server are invented, but what they say is read
 * like any other text: in French or in English, never half of each. Labels
 * a server's data would get from the dictionaries (episodes, counts, sizes,
 * language names) are built the same way here; only the prose a server
 * would send (synopses, track titles) is written twice, with `say`.
 */

/** A demo sentence in the language `t` reads now. */
export const say = (fr: string, en: string) => (textLocale() === 'en' ? en : fr)

/**
 * Demo data built in the language shown: built again the first time it is
 * read in another one, then kept. Consumers import it as a plain array or
 * object and read it while rendering, as they would `t`. Every language must
 * give the same shape (same keys, same lengths): only the text differs.
 */
export function perLocale<T extends object>(build: () => T): T {
  const built = new Map<Locale, T>()
  const now = () => {
    const l = textLocale()
    let v = built.get(l)
    if (!v) built.set(l, (v = build()))
    return v
  }
  return new Proxy(now(), {
    get: (_, key) => {
      const v = now()
      const x = Reflect.get(v, key, v)
      // Array methods called on the proxy run against the current build.
      return typeof x === 'function' && Array.isArray(v) ? x.bind(v) : x
    },
    has: (_, key) => Reflect.has(now(), key),
  })
}
