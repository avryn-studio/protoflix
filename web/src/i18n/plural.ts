/*
 * Helpers for the dictionaries: « 3 titres », « 1 title ». Each dictionary
 * passes its own language, so French counts 0 and 1 as singular.
 */

const rules = new Map<string, Intl.PluralRules>()
const numbers = new Map<string, Intl.NumberFormat>()

export function count(lang: string, n: number, one: string, other: string) {
  if (!rules.has(lang)) rules.set(lang, new Intl.PluralRules(lang))
  if (!numbers.has(lang)) numbers.set(lang, new Intl.NumberFormat(lang))
  return `${numbers.get(lang)!.format(n)} ${rules.get(lang)!.select(n) === 'one' ? one : other}`
}

/** Only the word: « titre » or « titres ». */
export function word(lang: string, n: number, one: string, other: string) {
  if (!rules.has(lang)) rules.set(lang, new Intl.PluralRules(lang))
  return rules.get(lang)!.select(n) === 'one' ? one : other
}
