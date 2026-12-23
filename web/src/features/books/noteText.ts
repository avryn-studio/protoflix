/** What a call to a note points to, as plain words; nothing when it is no short note. */
export function noteText(html: string, anchor: string) {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  const at = doc.querySelector(`[id="${CSS.escape(`b-${anchor}`)}"]`)
  const said = (e: Element | null) => (e?.textContent ?? '').replace(/\s+/g, ' ').trim()
  let e: Element | null = at?.closest('li, aside, dd, p, td, blockquote') ?? at // i18n-ignore: selector
  // The number alone, its words beside it.
  if (e && said(e).length < 6) e = said(e.nextElementSibling) ? e.nextElementSibling : e.parentElement
  const text = said(e).replace(/\s*[↩↑⏎]\uFE0E?\s*$/, '')
  return text.length > 1 && text.length <= 2500 ? text : ''
}

/** The words found from a place of a chapter, counted as the server counts; paragraphs stay apart. */
export function wordsFrom(body: HTMLElement, offset: number, size = 260) {
  const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT)
  const block = 'p, h1, h2, h3, h4, h5, h6, li, blockquote, td, dt, dd, div, section' // i18n-ignore: selector
  let at = 0
  let out = ''
  let last: Element | null = null
  while (walker.nextNode() && out.length < size + 40) {
    const s = (walker.currentNode as Text).data
    const from = Math.max(0, offset - at)
    at += s.length
    if (from >= s.length) continue
    const b = (walker.currentNode.parentElement as Element).closest(block)
    if (out && b !== last) out += ' '
    last = b
    out += s.slice(from)
  }
  // From the start of a word.
  if (offset > 0) out = out.slice(Math.max(0, out.slice(0, 40).search(/\s/)))
  return out.replace(/\s+/g, ' ').trim().slice(0, size)
}
