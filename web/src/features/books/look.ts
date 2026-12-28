import type { CSSProperties } from 'react'
import type { NoteColor } from './data'

/*
 * How a book is shown, kept on this device: a phone and a television do not want the
 * same letters. Colours are those of paper and ink; the reader's bars take them too.
 */

export type Paper = 'light' | 'sepia' | 'sage' | 'dark' | 'night'
export type Look = {
  /** auto: light or dark, as the device is. */
  theme: 'auto' | Paper
  /** How bright the page is, and how warm: 1 and 0 leave it alone. */
  bright: number
  warm: number
  /** Percent of the usual size. */
  size: number
  font: 'book' | 'serif' | 'sans'
  line: 'tight' | 'normal' | 'loose'
  margin: 'small' | 'medium' | 'large'
  align: 'book' | 'start' | 'justify'
  flow: 'pages' | 'scroll'
  /** Letters set apart. */
  airy: boolean
  /** Three lines in the light, the others behind a veil. */
  ruler: boolean
  /** Both edges turn the page forward. */
  oneHand: boolean
  /** How fast the text runs by itself: 1, as fast as one reads. */
  roll: number
  /** How a page gives way to the next. */
  turn: 'slide' | 'fade' | 'none'
  spread: boolean
  /** Of a PDF. */
  fit: 'page' | 'width' | 'real'
  zoom: number
  /** White on black: its pictures too. */
  invert: boolean
}

export const usual: Look & { theme: Paper } = { theme: 'dark', bright: 1, warm: 0, size: 100, font: 'book', line: 'normal', margin: 'medium', align: 'book', flow: 'pages', airy: false, ruler: false, oneHand: false, roll: 1, turn: 'slide', spread: true, fit: 'page', zoom: 1, invert: false }

export const papers = {
  light: { paper: '#fbfaf7', ink: '#1d1c1a', soft: '#c9c5bb', accent: '#8a4a12', raise: '#ffffff', dim: '#625e55' },
  sepia: { paper: '#f2e6cf', ink: '#3b2d1d', soft: '#cdb993', accent: '#8a3f0a', raise: '#faf1df', dim: '#6d5a40' },
  sage: { paper: '#e3eadf', ink: '#24301f', soft: '#b3c2ab', accent: '#2f6b3a', raise: '#eff4ec', dim: '#51604a' },
  dark: { paper: '#121214', ink: '#cfcfd3', soft: '#45454c', accent: '#e6ad78', raise: '#1c1c1f', dim: '#a3a3aa' },
  night: { paper: '#000000', ink: '#b3a797', soft: '#3a352e', accent: '#d9925a', raise: '#14120f', dim: '#94897a' },
} as const

/** The inks of a highlight, as the buttons show them; the page paints them lighter (frame/epub.css). */
export const inks: Record<NoteColor, string> = { yellow: '#f5c93b', green: '#5cc47c', blue: '#5f9ff2', pink: '#f0709f' }
export const inkOf = (c: NoteColor) => ({ '--c': inks[c] }) as CSSProperties
export const colors = Object.keys(inks) as NoteColor[]

export const isDark = (p: Paper) => p === 'dark' || p === 'night'
/** The paper of now. */
export const paperNow = (theme: Look['theme'], systemDark: boolean): Paper => (theme === 'auto' ? (systemDark ? 'dark' : 'light') : theme)

const KEY = 'protoflix.books.look' // i18n-ignore: storage key
const one = <T extends string>(v: unknown, from: readonly T[], or: T): T => (from.includes(v as T) ? (v as T) : or)
const between = (v: unknown, lo: number, hi: number, or: number) => (typeof v === 'number' && v >= lo && v <= hi ? v : or)

export const sizes = { min: 70, max: 220, step: 10 }
export const dims = { min: 0.35 }
export const rolls = { min: 0.3, max: 3, step: 0.1 }
export const zooms = { min: 0.5, max: 5 }

/** What was kept, whatever it holds: anything unknown takes the usual value. */
export function parseLook(raw: string | null): Look {
  let v: Partial<Record<keyof Look, unknown>> = {}
  try {
    const got: unknown = JSON.parse(raw ?? '{}')
    if (got && typeof got === 'object') v = got
  } catch {
    // not ours: the usual look
  }
  return {
    theme: one(v.theme, ['auto', 'light', 'sepia', 'sage', 'dark', 'night'], usual.theme),
    bright: between(v.bright, dims.min, 1, usual.bright),
    warm: between(v.warm, 0, 1, usual.warm),
    size: between(v.size, sizes.min, sizes.max, usual.size),
    font: one(v.font, ['book', 'serif', 'sans'], usual.font),
    line: one(v.line, ['tight', 'normal', 'loose'], usual.line),
    margin: one(v.margin, ['small', 'medium', 'large'], usual.margin),
    align: one(v.align, ['book', 'start', 'justify'], usual.align),
    flow: one(v.flow, ['pages', 'scroll'], usual.flow),
    airy: v.airy === true,
    ruler: v.ruler === true,
    oneHand: v.oneHand === true,
    roll: between(v.roll, rolls.min, rolls.max, usual.roll),
    turn: one(v.turn, ['slide', 'fade', 'none'], usual.turn),
    spread: typeof v.spread === 'boolean' ? v.spread : usual.spread,
    fit: one(v.fit, ['page', 'width', 'real'], usual.fit),
    zoom: between(v.zoom, zooms.min, zooms.max, usual.zoom),
    invert: v.invert === true,
  }
}

export function loadLook(): Look {
  try {
    return parseLook(localStorage.getItem(KEY))
  } catch {
    return usual
  }
}

export function keepLook(l: Look) {
  try {
    localStorage.setItem(KEY, JSON.stringify(l))
  } catch {
    // private browsing: kept for this visit only
  }
}

export const families = { book: '', serif: "'Iowan Old Style', 'Sitka Text', Charter, Georgia, 'Noto Serif', 'Liberation Serif', serif", sans: "system-ui, 'Segoe UI', Roboto, 'Noto Sans', sans-serif" } // i18n-ignore: fonts
const lineHeights = { tight: 1.35, normal: 1.6, loose: 1.9 }
const marginShare = { small: 0.035, medium: 0.07, large: 0.12 }

/** The frame's measures for a room of this width: what frame/epub.js reads. */
export function frameSettings(l: Look & { theme: Paper }, width: number, nextLabel: string, hasNext: boolean, auto = 0) {
  const phone = width < 700
  const size = ((phone ? 17 : 19) * l.size) / 100
  const paged = l.flow === 'pages'
  // About 68 letters to a line, whatever the size of the letters.
  const measure = size * 34
  const margin = Math.round(marginShare[l.margin] * Math.min(width, 900)) + (phone ? 4 : 0)
  const columns = paged && l.spread && !l.ruler && width >= 1100 && width >= 2 * size * 20 ? 2 : 1
  const frame = columns === 2 ? Math.min(width, Math.round(2 * measure + 4 * margin)) : width
  const p = papers[l.theme]
  return {
    frame,
    settings: {
      paged,
      columns,
      size,
      line: lineHeights[l.line],
      forceLine: l.line !== 'normal',
      family: families[l.font],
      align: l.align,
      side: columns === 2 ? margin : Math.max(margin, Math.round((width - measure) / 2)),
      top: phone ? 12 : 24,
      paper: p.paper,
      ink: p.ink,
      soft: p.soft,
      accent: p.accent,
      dark: isDark(l.theme),
      // On white paper a book keeps its own colours.
      recolor: l.theme !== 'light',
      airy: l.airy,
      ruler: l.ruler,
      oneHand: l.oneHand,
      auto,
      turn: l.turn,
      nextLabel,
      hasNext,
    },
  }
}
export type FrameSettings = ReturnType<typeof frameSettings>['settings']

// ---------- where one is ----------

/** Chapters weigh what they hold; a book of pictures alone, the same each. */
const weights = (lengths: number[]) => {
  const total = lengths.reduce((a, b) => a + b, 0)
  return total < lengths.length * 40 ? lengths.map(() => 1) : lengths.map((n) => Math.max(n, 1))
}

export function percentAt(lengths: number[], chapter: number, offset: number) {
  const w = weights(lengths)
  const total = w.reduce((a, b) => a + b, 0)
  if (!total) return 0
  const before = w.slice(0, chapter).reduce((a, b) => a + b, 0)
  const inside = lengths[chapter] > 0 ? Math.min(1, offset / lengths[chapter]) * (w[chapter] ?? 0) : 0
  return Math.min(1, (before + inside) / total)
}

export function placeAt(lengths: number[], percent: number) {
  const w = weights(lengths)
  let left = Math.min(1, Math.max(0, percent)) * w.reduce((a, b) => a + b, 0)
  for (let i = 0; i < w.length; i++) {
    if (left < w[i] || i === w.length - 1) return { place: i, offset: Math.floor(Math.min(1, left / w[i]) * lengths[i]) }
    left -= w[i]
  }
  return { place: 0, offset: 0 }
}

type Toc = { title: string; chapter: number; offset: number; children?: Toc[] }
export type TocLine = { title: string; chapter: number; offset: number; depth: number }

export function flatten(toc: Toc[], depth = 0): TocLine[] {
  return toc.flatMap((e) => [{ title: e.title, chapter: e.chapter, offset: e.offset, depth }, ...flatten(e.children ?? [], depth + 1)])
}

/** Letters under each entry, up to the next one. */
export function spans(lines: TocLine[], lengths: number[]) {
  const before: number[] = []
  let sum = 0
  for (const n of lengths) {
    before.push(sum)
    sum += n
  }
  const at = lines.map((l) => (l.chapter < 0 ? -1 : (before[l.chapter] ?? sum) + l.offset))
  return at.map((a, i) => (a < 0 ? 0 : Math.max(0, (at.slice(i + 1).find((b) => b >= 0) ?? sum) - a)))
}

/** The entry one is under: the last that starts at or before this place. */
export function entryAt(lines: TocLine[], place: number, offset: number) {
  let found = -1
  lines.forEach((l, i) => {
    if (l.chapter >= 0 && (l.chapter < place || (l.chapter === place && l.offset <= offset)) && (found < 0 || l.chapter > lines[found].chapter || (l.chapter === lines[found].chapter && l.offset >= lines[found].offset))) found = i
  })
  return found
}
