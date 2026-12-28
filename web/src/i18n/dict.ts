import { fr, type FrBooks, type FrConsole, type FrMyLibrary } from './fr'
import { applyLocale, getLocale, type Locale } from './locale'

/*
 * The dictionaries (frontend.md §3.8, decision D3: no dependency). French is
 * the reference: every shipped language has its type, so a key missing in
 * en/ breaks the build. Plain strings, or functions for text with values
 * (counts, names): `t.downloads.left(3)`.
 */

export type Dict = typeof fr & FrConsole & FrBooks & FrMyLibrary

/**
 * French ships in the first load (the reference, and the language of most
 * accounts), except the management console's text (manage, server), which
 * only administrators read: it comes with the console (loadConsoleText).
 * Every other language is its own chunk, whole, fetched when chosen.
 */
const dictionaries: Partial<Record<Locale, Dict>> = { fr: fr as Dict }
const loaders: Record<Exclude<Locale, 'fr'>, () => Promise<Dict>> = {
  // Chunks fetched together, each within the chunk budget: the whole language is there at once.
  en: () =>
    Promise.all([import('./en'), import('./en/console'), import('./en/serverModules'), import('./en/books'), import('./en/myLibrary')]).then(
      ([m, c, x, b, p]) => ({ ...m.en, ...c.enConsole, books: b.default, myLibrary: p.default, server: { ...c.enConsole.server, ...x.default } }) as Dict,
    ),
}

/** Namespaces that are not there until the console's text is fetched (migration too, read only under /admin: left out to spare the first load). */
const CONSOLE = new Set<PropertyKey>(['manage', 'server', 'books', 'myLibrary']) // i18n-ignore: namespace names
let consoleText: Promise<void> | null = null

/** Fetches the console's French text, once (awaited by the /admin route before it renders). */
export function loadConsoleText() {
  // Two chunks, each within the page budget: the modules' and the studio's text apart.
  consoleText ??= Promise.all([import('./fr/console'), import('./fr/serverModules')]).then(([m, x]) => {
    Object.assign(fr, m.frConsole, { server: { ...m.frConsole.server, ...x.default } })
  })
  return consoleText
}

let booksText: Promise<void> | null = null

/** Fetches the French text of the books' pages, once (awaited by their routes). */
export function loadBooksText() {
  booksText ??= import('./fr/books').then((m) => {
    Object.assign(fr, { books: m.default })
  })
  return booksText
}

let myLibraryText: Promise<void> | null = null

/** Fetches the French text of the private space, once (awaited by its route). */
export function loadMyLibraryText() {
  myLibraryText ??= import('./fr/myLibrary').then((m) => {
    Object.assign(fr, { myLibrary: m.default })
  })
  return myLibraryText
}

/** Fetches a language's dictionary, once. */
export async function loadLocale(l: Locale) {
  if (!dictionaries[l] && l !== 'fr') dictionaries[l] = await loaders[l]()
}

/** Shows the interface in this language, its dictionary fetched first if needed. */
export async function setLocale(l: Locale) {
  await loadLocale(l)
  applyLocale(l)
}

/**
 * The text of the language shown now: `t.common.cancel`. Read it while
 * rendering (or in a function called then), never into a module constant:
 * a constant keeps the language the module was loaded in.
 */
export const t: Dict = new Proxy({} as Dict, {
  get: (_, ns) => {
    const text = (dictionaries[getLocale()] ?? (fr as Dict))[ns as keyof Dict] ?? (fr as Dict)[ns as keyof Dict]
    if (text === undefined && CONSOLE.has(ns)) throw new Error(`console text read before loadConsoleText(): t.${String(ns)}`) // i18n-ignore: developer error
    return text
  },
})

/** The language `t` reads now: the one shown, or French while its dictionary is still on its way. */
export const textLocale = (): Locale => (dictionaries[getLocale()] ? getLocale() : 'fr')

/** One language's text, whatever is shown, once loaded (French until then). */
export const dictionary = (l: Locale): Dict => dictionaries[l] ?? (fr as Dict)
