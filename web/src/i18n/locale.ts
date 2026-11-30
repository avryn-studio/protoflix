import { useSyncExternalStore } from 'react'

/*
 * The interface's language (frontend.md §3.8). One per browser tab at a time,
 * resolved from the account (me.locale), else the server's default language,
 * else the browser's, else French. Changing it re-renders the whole app
 * (main.tsx keys the tree on it): nothing keeps text from the former one.
 */

/** The languages this client has a complete dictionary for. */
export const LOCALES = ['fr', 'en'] as const
export type Locale = (typeof LOCALES)[number]

/** A language tag this client can show (`fr-CA` → `fr`), or null. */
export function supported(tag?: string | null): Locale | null {
  const base = tag?.trim().toLowerCase().split(/[-_]/)[0]
  return (LOCALES as readonly string[]).includes(base ?? '') ? (base as Locale) : null
}

const KEY = 'protoflix.locale'

/** Before anything is known: the language last shown here, else the browser's first one we have. */
function first(): Locale {
  // Unit tests read the reference language, whatever the machine's.
  if (import.meta.env.MODE === 'test') return 'fr'
  try {
    const kept = supported(localStorage.getItem(KEY))
    if (kept) return kept
  } catch {
    /* no storage */
  }
  const langs = typeof navigator === 'undefined' ? [] : navigator.languages ?? [navigator.language]
  for (const l of langs) {
    const s = supported(l)
    if (s) return s
  }
  return 'fr'
}

let current: Locale = first()
const listeners = new Set<() => void>()
if (typeof document !== 'undefined') document.documentElement.lang = current

export const getLocale = () => current

/** Shows this language; its dictionary must be loaded (setLocale in dict.ts does both). */
export function applyLocale(next: Locale) {
  if (next === current) return
  current = next
  try {
    localStorage.setItem(KEY, next)
  } catch {
    /* no storage */
  }
  if (typeof document !== 'undefined') document.documentElement.lang = next
  listeners.forEach((l) => l())
}

export const onLocale = (l: () => void) => {
  listeners.add(l)
  return () => void listeners.delete(l)
}

export const useLocale = () => useSyncExternalStore(onLocale, getLocale)

/** The language a person sees: their account's, else the server's, else this browser's guess. */
export function resolveLocale(account?: string | null, server?: string | null): Locale {
  return supported(account) ?? supported(server) ?? first()
}

/** The name of each interface language, in itself (shown in the language picker). */
export const localeNames: Record<Locale, string> = { fr: 'Français', en: 'English' } // i18n-ignore: endonyms
