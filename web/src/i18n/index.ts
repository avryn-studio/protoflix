/*
 * Languages of the interface (frontend.md §3.8). Every text a person reads
 * comes from here: `t.<namespace>.<key>`, with the dictionaries in fr/ (the
 * reference) and en/. Numbers, sizes, durations and dates go through the
 * formatters below, in the same language.
 */

export { t, dictionary, textLocale, loadLocale, loadBooksText, loadConsoleText, loadMyLibraryText, setLocale, type Dict } from './dict'
export { getLocale, useLocale, resolveLocale, supported, onLocale, LOCALES, localeNames, type Locale } from './locale'
export * from './format'
export { languageName, normLanguage, sameLanguage, commonLanguages } from './languages'
