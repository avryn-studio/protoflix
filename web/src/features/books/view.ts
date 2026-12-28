import type { Ref } from 'react'
import type { Book, BookFile, BookNote, Content, Hit, Hits } from './data'
import type { Look, Paper } from './look'

/** Where the reader stands, as a view says it. */
export type Shown = {
  /** Chapter of an EPUB, page of a PDF, from 0. */
  place: number
  /** The last page on the screen, when several are (PDF). */
  through?: number
  offset: number
  /** The first offset that is not on the screen any more. */
  until: number
  percent: number
  /** Pages of the chapter at this size (EPUB). */
  page: number
  pages: number
  /** The end of the book is on the screen. */
  end: boolean
  /** The first words shown: the name of a bookmark. */
  text: string
}

/** Read through from one screen to the next, not jumped to: only that ends a book. */
export const follows = (before: Shown, s: Shown) =>
  s.place === before.place ? s.offset <= before.until && s.offset >= before.offset : s.place === (before.through ?? before.place) + 1 && s.page === 0 && before.page >= before.pages - 1

/** A place of the window, for what is put beside it. */
export type Box = { left: number; top: number; width: number; height: number }
export type Passage = { offset: number; length: number; text: string }

export type Target = { place: number; offset?: number; anchor?: string; end?: boolean; /** Reached by turning the page, forward or back. */ turn?: 1 | -1 }

export type ViewHandle = {
  /** `line`: the ruler moves first, when there is one. */
  step: (by: 1 | -1, line?: boolean) => void
  /** The words found at a place, without going there. */
  peek: (to: Target) => Promise<string>
  go: (to: Target) => void
  /** One step larger or smaller, from the size shown (PDF). */
  zoom?: (by: 1 | -1) => void
  search: (q: string, signal: AbortSignal) => Promise<Hits & { noText?: boolean }>
  highlight: (hits: Hit[], current: Hit | null) => void
  focus: () => void
  /** The sentences of the chapter shown; none where nothing can be read aloud. */
  sentences: () => Promise<Passage[]>
  /** The sentence being read aloud: shown, and followed. */
  speak: (p: Passage | null) => void
  unselect: () => void
}

export type ViewProps = {
  ref: Ref<ViewHandle>
  book: Book
  file: BookFile
  content: Content
  look: Look & { theme: Paper }
  /** The highlights of this file. */
  notes: BookNote[]
  start: Target
  onShown: (s: Shown) => void
  /** Past the last page. */
  onEnd: () => void
  onTap: () => void
  onKey: (key: string, ctrl: boolean) => void
  /** A link of the book, before it is followed. */
  onLink: () => void
  onExternal: (url: string) => void
  /** Words chosen, or none any more. */
  onSelect: (p: (Passage & { box: Box }) | null) => void
  onMark: (id: string, box: Box) => void
  onFootnote: (text: string, to: Target, box: Box) => void
  /** A finger along the edge: so much brighter, or dimmer. */
  onBright: (by: number) => void
  /** Letters a second the text runs by itself; 0: it waits. */
  auto: number
  onPicture: (picture: Blob, alt: string) => void
  /** A size chosen on the page itself; `page`: small enough to be the whole page. */
  onZoom: (zoom: number | 'page') => void
}
