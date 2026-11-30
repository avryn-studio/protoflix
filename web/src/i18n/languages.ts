import { dictionary } from './dict'
import { getLocale, supported } from './locale'

/*
 * Languages (frontend.md §3.8). Tracks carry what the file says, read by
 * ffprobe: ISO 639-2 (`fre` or `fra`, `eng`, `ger`…), empty or `und` when
 * untagged. The account's preferences are BCP 47 (`fr`, `pt-BR`). One
 * function brings every form to the same language: normLanguage.
 */

/** ISO 639-2/B → 639-2/T: the 20 languages whose two codes differ (the standard lists them). */
const bToT: Record<string, string> = {
  alb: 'sqi',
  arm: 'hye',
  baq: 'eus',
  bur: 'mya',
  chi: 'zho',
  cze: 'ces',
  dut: 'nld',
  fre: 'fra',
  geo: 'kat',
  ger: 'deu',
  gre: 'ell',
  ice: 'isl',
  mac: 'mkd',
  mao: 'mri',
  may: 'msa',
  per: 'fas',
  rum: 'ron',
  slo: 'slk',
  tib: 'bod',
  wel: 'cym',
}

/** ISO 639-2/T → 639-1, for the languages files are commonly tagged in. */
const tToOne: Record<string, string> = {
  afr: 'af', ara: 'ar', bel: 'be', ben: 'bn', bod: 'bo', bos: 'bs', bul: 'bg', cat: 'ca', ces: 'cs', cym: 'cy',
  dan: 'da', deu: 'de', ell: 'el', eng: 'en', est: 'et', eus: 'eu', fas: 'fa', fil: 'tl', fin: 'fi', fra: 'fr',
  gle: 'ga', glg: 'gl', guj: 'gu', heb: 'he', hin: 'hi', hrv: 'hr', hun: 'hu', hye: 'hy', ind: 'id', isl: 'is',
  ita: 'it', jpn: 'ja', kat: 'ka', kaz: 'kk', khm: 'km', kor: 'ko', lao: 'lo', lav: 'lv', lit: 'lt', mal: 'ml',
  mar: 'mr', mkd: 'mk', mon: 'mn', mri: 'mi', msa: 'ms', mya: 'my', nep: 'ne', nld: 'nl', nob: 'nb', nno: 'nn',
  nor: 'no', pan: 'pa', pol: 'pl', por: 'pt', ron: 'ro', rus: 'ru', sin: 'si', slk: 'sk', slv: 'sl', som: 'so',
  spa: 'es', sqi: 'sq', srp: 'sr', swa: 'sw', swe: 'sv', tam: 'ta', tel: 'te', tgl: 'tl', tha: 'th', tur: 'tr',
  ukr: 'uk', urd: 'ur', uzb: 'uz', vie: 'vi', yid: 'yi', zho: 'zh', zul: 'zu',
}

/**
 * One form for a language: ISO 639-1 when it has one (`fr`), else 639-2/T
 * (`haw`); the region is dropped (`pt-BR` → `pt`). null for an untagged or
 * unknown track (`''`, `und`, `mis`, `mul`, `zxx`): never chosen by preference.
 */
export function normLanguage(code?: string | null): string | null {
  if (!code) return null
  const base = code.trim().toLowerCase().split(/[-_]/)[0]
  if (!base || base === 'und' || base === 'mis' || base === 'mul' || base === 'zxx') return null
  if (base.length === 2) return base
  if (base.length !== 3) return null
  const t = bToT[base] ?? base
  return tToOne[t] ?? t
}

/** Whether two codes, in any form, name the same language. */
export const sameLanguage = (a?: string | null, b?: string | null) => {
  const x = normLanguage(a)
  return x !== null && x === normLanguage(b)
}

/** A language's name in the interface's language: « Français », « Japonais » ; « Langue inconnue » when untagged. */
export function languageName(code?: string | null, locale: string = getLocale()): string {
  const n = normLanguage(code)
  if (!n) return dictionary(supported(locale) ?? 'fr').common.unknownLanguage
  try {
    const name = new Intl.DisplayNames([locale], { type: 'language' }).of(n)
    return name ? name[0].toLocaleUpperCase(locale) + name.slice(1) : n
  } catch {
    return n
  }
}

/** Languages offered first when choosing a preference (any other can be typed). */
export const commonLanguages = ['fr', 'en', 'es', 'de', 'it', 'pt', 'nl', 'ja', 'ko', 'zh', 'ru', 'ar', 'sv', 'da', 'no', 'fi', 'pl', 'tr', 'he', 'hi']
