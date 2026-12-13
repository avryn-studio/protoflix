import type { SearchResult } from '../../lib/downloads'

/*
 * What a search result's title says of the file, and the choices made from it. Only
 * what the name states: nothing is asked of anyone.
 */

export type Quality = '2160p' | '1080p' | '720p' | 'sd'
export type Language = 'fr' | 'vost'
export type Facts = { quality?: Quality; language?: Language; tags: string[]; name: string; years: string; set: boolean }

/** Where a release's name stops being a title: its year, season, quality, language or source. */
const TAIL = /[([]?\b(?:(?:19|20)\d\d\b|S\d{1,2}(?:E\d+)?\b|Saison\b|2160p|1080[pi]|720p|576p|480p|4K|UHD|MULTi|VF[FQI2]?|VOSTFR|TRUEFRENCH|FRENCH|BluRay|Blu-Ray|WEB|HDLight|4KLight|REMUX|DVD(?:Rip)?|HDTV|iNT[EÉ]GRALE|COLLECTION|COFFRET|CUSTOM|PROPER|REPACK|COMPLETE)\b/gi
const SET = /\b(?:collection|int[ée]grale|coffret|saga|(?:tri|quadri|t[ée]tra|penta|hexa|antho|duo)log(?:ie|y)|complete)\b/i

/** The title as one says it, and its years: « Transformers.2007.MULTi… » is Transformers, 2007. */
function nameOf(title: string): { name: string; years: string; set: boolean } {
  const plain = title.replace(/[._]+/g, ' ').replace(/\s+/g, ' ').trim()
  let cut = plain.length
  // Not at the very start: « 1917 2019 » and « 2012 2009 » are titles first.
  for (const m of plain.matchAll(TAIL)) {
    if (m.index > 1) {
      cut = m.index
      break
    }
  }
  const name = plain.slice(0, cut).replace(/[\s\-–([]+$/, '')
  const rest = plain.slice(cut)
  const range = /\b((?:19|20)\d\d)\s*[- ]\s*((?:19|20)\d\d)\b/.exec(rest)
  const season = /\bS(\d{1,2})(?:E(\d{1,3}))?\b/i.exec(rest)?.[0].toUpperCase()
  const years = range ? `${range[1]}–${range[2]}` : (/\b(?:19|20)\d\d\b/.exec(rest)?.[0] ?? '')
  return { name: name || plain, years: [season, years].filter(Boolean).join(' · '), set: SET.test(plain) || !!range }
}

const has = (title: string, re: RegExp) => re.test(title)

export function factsOf(title: string): Facts {
  const quality: Quality | undefined = has(title, /\b(2160p|4K|UHD|4KLight)\b/i)
    ? '2160p'
    : has(title, /\b1080[pi]\b/i)
      ? '1080p'
      : has(title, /\b720p\b/i)
        ? '720p'
        : has(title, /\b(576p|480p|DVD(Rip|R|5|9)?|XviD)\b/i)
          ? 'sd'
          : undefined
  // MULTi carries the original track too; VOSTFR alone has no French voice.
  const voice = has(title, /\b(MULTi|VF[FQIF2]?|TRUEFRENCH|FRENCH)\b/i)
  const language: Language | undefined = voice ? 'fr' : has(title, /\b(VOSTFR|SUBFRENCH)\b/i) ? 'vost' : undefined
  const tags = [
    quality === '2160p' ? '4K' : quality === 'sd' ? 'SD' : quality,
    // i18n-ignore: brand
    has(title, /\b(DV|DoVi|DOLBY[ .]VISION)\b/i) ? 'Dolby Vision' : undefined,
    has(title, /\bHDR(10)?(\+|PLUS)?(?![a-z])/i) ? 'HDR' : undefined,
    /\b(MULTi|VOSTFR|TRUEFRENCH|VFF|VFQ|VF2|VFI)\b/i.exec(title)?.[0].toUpperCase(),
    has(title, /\bREMUX\b/i) ? 'REMUX' : has(title, /\b(4KLight|HDLight)\b/i) ? 'Light' : has(title, /\bWEB([ .-]?(DL|Rip))?\b/i) ? 'WEB' : has(title, /\bBlu-?Ray\b/i) ? 'Blu-ray' : undefined,
    has(title, /\b(x265|H\.?265|HEVC)\b/i) ? 'H.265' : has(title, /\b(x264|H\.?264|AVC)\b/i) ? 'H.264' : has(title, /\bAV1\b/i) ? 'AV1' : undefined,
    has(title, /\bAtmos\b/i) ? 'Atmos' : undefined,
    has(title, /\bFLAC\b/i) ? 'FLAC' : undefined,
  ].filter((x): x is string => !!x)
  return { quality, language, tags, ...nameOf(title) }
}

export type Found = SearchResult & { facts: Facts; key: string }
export type Sort = 'seeders' | 'leechers' | 'recent' | 'smallest' | 'largest'
export type Filters = { kind: string; quality: string; language: string; sort: Sort }
export const noFilters: Filters = { kind: '', quality: '', language: '', sort: 'seeders' }

/** Adds a page to what is shown, without what it already holds. */
export function merge(list: Found[], page: SearchResult[]): Found[] {
  const seen = new Set(list.map((r) => r.key))
  const out = [...list]
  for (const r of page) {
    const key = r.magnet || `${r.source}|${r.title}|${r.size}`
    if (seen.has(key)) continue
    seen.add(key)
    out.push({ ...r, key, facts: factsOf(r.title) })
  }
  return out
}

const order: Record<Sort, (a: Found, b: Found) => number> = {
  seeders: (a, b) => b.seeders - a.seeders,
  leechers: (a, b) => (b.leechers ?? -1) - (a.leechers ?? -1),
  recent: (a, b) => (b.published ?? '').localeCompare(a.published ?? ''),
  // An unknown size goes last either way.
  smallest: (a, b) => (a.size || Infinity) - (b.size || Infinity) || 0,
  largest: (a, b) => b.size - a.size,
}

export const choose = (list: Found[], f: Filters): Found[] =>
  list
    .filter((r) => (!f.kind || r.kind === f.kind) && (!f.quality || r.facts.quality === f.quality) && (!f.language || r.facts.language === f.language))
    .sort(order[f.sort])
