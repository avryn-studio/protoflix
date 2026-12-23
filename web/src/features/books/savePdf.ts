import { api } from '../../lib/api'
import { booksApi } from './data'
import type { Content } from './data'

/*
 * A book on sheets of paper, for the browser to save as a PDF (ADR 0076). The browser
 * prints: it has the letters of every script, breaks the pages, and keeps the links; a
 * server would need a library and fonts for each. The chapters come cleaned by the server
 * and are laid in a hidden frame where no script runs.
 */

export type Printed = { html: string; styles: string[]; resources: number[]; body_class?: string; language?: string; direction?: string; width?: number; height?: number }

// i18n-ignore: CSS
const paper = `
@page { margin: 20mm 18mm 22mm; @bottom-center { content: counter(page); font: 9pt serif; color: #555; } }
html { font: 11.5pt/1.5 Georgia, 'Times New Roman', serif; color: #000; background: #fff; }
body { margin: 0; overflow-wrap: break-word; }
section { break-before: page; }
section:first-child { break-before: auto; }
p { orphans: 2; widows: 2; }
h1, h2, h3, h4 { break-after: avoid; }
img, svg { max-width: 100%; max-height: 240mm; height: auto; object-fit: contain; break-inside: avoid; }
figure { margin: 1em 0; text-align: center; break-inside: avoid; }
pre { white-space: pre-wrap; }
a { color: inherit; }
section.fixed { position: relative; overflow: hidden; }
`

/** Puts the chapters into a document. `urls` gives the address of each picture. */
export function lay(doc: Document, chapters: Printed[], urls: Map<number, string>, book: { title: string; language?: string; rtl?: boolean; fixed?: boolean }) {
  doc.title = book.title
  doc.documentElement.lang = book.language ?? ''
  const css = (text: string) => {
    const s = doc.createElement('style')
    s.textContent = text
    doc.head.append(s)
  }
  css(paper)
  const pictured = (text: string) => text.replace(/url\("pf-res:(\d+)"\)/g, (_, n: string) => (urls.has(Number(n)) ? `url("${urls.get(Number(n))}")` : 'none'))
  for (const text of new Set(chapters.flatMap((c) => c.styles))) css(pictured(text))
  chapters.forEach((c, n) => {
    const s = doc.createElement('section')
    s.innerHTML = c.html
    // Two chapters may use the same names: each has its own, and links follow.
    for (const e of s.querySelectorAll('[id]')) e.id = `c${n}-${e.id}`
    s.id = `c${n}`
    s.className = c.body_class ?? ''
    if (c.language) s.lang = c.language
    s.dir = c.direction || (book.rtl ? 'rtl' : 'ltr')
    if (book.fixed && c.width && c.height) {
      s.classList.add('fixed')
      s.style.width = `${c.width}px`
      s.style.height = `${c.height}px`
    }
    for (const a of s.querySelectorAll<HTMLElement>('a[data-chapter]')) {
      const { chapter, anchor } = a.dataset
      const to = `c${chapter}`
      a.setAttribute('href', `#${anchor ? `${to}-b-${anchor}` : to}`)
    }
    for (const img of s.querySelectorAll<HTMLImageElement>('img[data-res]')) {
      const url = urls.get(Number(img.dataset.res))
      if (url) img.src = url
      else img.remove()
    }
    doc.body.append(s)
  })
}

let clean = () => {}

/** Gathers the whole book, then opens the browser's print window. `ready` is told just before. */
export async function savePdf(book: { id: string; title: string }, file: string, language: string | undefined, signal: AbortSignal, ready: () => void) {
  clean()
  const base = booksApi.fileUrl(book.id, file)
  const content: Content = await booksApi.content(book.id, file, signal)
  const chapters: Printed[] = []
  for (let n = 0; n < content.lengths.length; n++) chapters.push(await api<Printed>(`${base}/chapters/${n}`, { signal }))

  const urls = new Map<number, string>()
  const frame = document.createElement('iframe')
  // No « allow-scripts »: nothing a book holds can run, though this page reaches in to print.
  frame.setAttribute('sandbox', 'allow-same-origin allow-modals') // i18n-ignore: HTML
  frame.setAttribute('aria-hidden', 'true')
  frame.tabIndex = -1
  frame.style.cssText = 'position:fixed;left:-10000px;top:0;width:800px;height:1000px;border:0;visibility:hidden' // i18n-ignore: HTML
  const before = document.title
  clean = () => {
    clean = () => {}
    frame.remove()
    for (const u of urls.values()) URL.revokeObjectURL(u)
    if (document.title === book.title) document.title = before
  }
  try {
    for (const id of new Set(chapters.flatMap((c) => c.resources))) {
      const res = await fetch(`${base}/resources/${id}`, { credentials: 'include', signal })
      // A picture missing from the book is left out.
      if (res.ok) urls.set(id, URL.createObjectURL(await res.blob()))
    }
    await new Promise<void>((done) => {
      frame.addEventListener('load', () => done(), { once: true })
      frame.srcdoc = '<!doctype html><html><head><meta charset="utf-8"></head><body></body></html>' // i18n-ignore: HTML
      document.body.append(frame)
    })
    const doc = frame.contentDocument!
    lay(doc, chapters, urls, { title: book.title, language, rtl: content.rtl, fixed: content.fixed })
    await Promise.all([...doc.images].map((i) => i.decode().catch(() => {})))
    signal.throwIfAborted()
    ready()
    // The notice shows first: the print window holds the page still.
    await new Promise((r) => setTimeout(r, 300))
    signal.throwIfAborted()
    document.title = book.title // the name some browsers propose for the file
    const w = frame.contentWindow!
    // Some browsers print after they answer: what they print stays a while.
    w.addEventListener('afterprint', () => setTimeout(clean, 60_000), { once: true })
    w.focus()
    w.print()
    document.title = before
  } catch (e) {
    clean()
    throw e
  }
}
