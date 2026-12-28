'use strict'
// The page a chapter is shown in. It receives everything by messages and asks for
// nothing: see frame.go. Places are counted in the chapter's text, in UTF-16 units, as
// the server counts them: they hold whatever the size of the letters or of the screen.
;(() => {
  const root = document.documentElement
  const pf = document.getElementById('pf')
  const next = document.getElementById('pf-next')
  let port = null
  let settings = { paged: true, columns: 1 }
  let fixed = null // {width, height} of a page laid out by the publisher
  let rtl = false
  let page = 0
  let pages = 1
  let nodes = [] // the text, node by node: {node, at}
  let length = 0
  let place = 0 // kept across a new layout
  let edges = { first: true, last: true } // of the book
  let pictures = new Map() // resource of the book → its blob, kept from a chapter to the next
  let sheets = []
  let sheetText = null
  let ghost = null // the chapter left, while it slides away
  let marks = [] // the passages highlighted in this chapter
  let ready = false
  let timer = 0

  // In the applications the page is the whole WebView, with nobody around it: the port comes from
  // the application itself, and only carries text (apps/core, books/Frame.kt).
  const alone = parent === window
  const send = (message) => port && port.postMessage(alone ? JSON.stringify(message) : message)
  const bytes = (b64) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))
  // A screen is not always a whole number of pixels wide (426.67 on a phone, a zoomed window): innerWidth is
  // rounded, and page after page the text slid out of its margin.
  const wide = () => root.getBoundingClientRect().width || innerWidth
  const calm = () => settings.calm || matchMedia('(prefers-reduced-motion: reduce)').matches

  // ---------- the chapter ----------

  // Sizes fixed in points would not follow the reader's choice. A run of digits is read once: written
  // otherwise, a sheet made for it kept the page busy for minutes.
  const relative = (css) =>
    css.replace(/(font-size\s*:\s*)(\d+(?:\.\d+)?|\.\d+)(px|pt)/gi, (_, a, n, unit) => a + ((unit.toLowerCase() === 'pt' ? n * 4 / 3 : n) / 16).toFixed(4) + 'rem')

  function show(chapter) {
    const by = ready && !fixed && !calm() && settings.turn !== 'none' ? Math.sign(chapter.from || 0) : 0
    ready = false
    const before = pictures
    const urls = (pictures = new Map())
    for (const r of chapter.resources) {
      const id = String(r.id)
      urls.set(id, before.get(id) || URL.createObjectURL(new Blob([r.data || bytes(r.b64)], { type: r.type })))
      before.delete(id)
    }
    for (const url of before.values()) URL.revokeObjectURL(url)
    const texts = chapter.styles.map((text) => relative(text).replace(/url\("pf-res:(\d+)"\)/g, (_, n) => (urls.has(n) ? `url("${urls.get(n)}")` : 'none')))
    if (ghost) ghost.remove()
    ghost = null
    if (texts.join('\0') !== sheetText) {
      for (const s of sheets) s.remove()
      const own = document.querySelector('style')
      sheets = texts.map((text) => {
        const s = document.createElement('style')
        s.textContent = text
        document.head.insertBefore(s, own)
        return s
      })
      sheetText = texts.join('\0')
    } else if (by && settings.paged && settings.turn === 'slide' && !(chapter.width > 0 && chapter.height > 0 && chapter.fixed)) {
      // Dressed the same: the page left stays in sight and slides away with the new one.
      ghost = pf.cloneNode(false)
      ghost.className = 'pf-ghost'
      ghost.setAttribute('aria-hidden', 'true')
      ghost.inert = true
      ghost.home = shift()
      while (pf.firstChild) ghost.append(pf.firstChild)
      pf.after(ghost)
    }
    edges = { first: chapter.first === true, last: chapter.last === true }
    marks = []
    paint()
    document.body.className = chapter.body_class || ''
    root.lang = chapter.language || chapter.book_language || ''
    rtl = chapter.direction === 'rtl'
    pf.dir = rtl ? 'rtl' : 'ltr'
    fixed = chapter.width > 0 && chapter.height > 0 && chapter.fixed ? { width: chapter.width, height: chapter.height } : null
    // Cleaned by the server; no script would run here in any case.
    pf.innerHTML = chapter.html
    for (const e of pf.querySelectorAll('[style*="font-size"]')) e.setAttribute('style', relative(e.getAttribute('style')))
    const waiting = []
    for (const img of pf.querySelectorAll('img[data-res]')) {
      const url = urls.get(img.dataset.res)
      if (!url) continue
      img.src = url
      img.decoding = 'async'
      waiting.push(img.decode().catch(() => {}))
    }
    nodes = []
    length = 0
    const walker = document.createTreeWalker(pf, NodeFilter.SHOW_TEXT)
    while (walker.nextNode()) {
      hold(walker.currentNode)
      nodes.push({ node: walker.currentNode, at: length })
      length += walker.currentNode.data.length
    }
    const at = chapter.at || {}
    place = at.end ? length : at.anchor ? anchorOffset(at.anchor) : Math.min(at.offset || 0, length)
    const wantEnd = Boolean(at.end)
    const settle = () => {
      layout(wantEnd)
      ready = true
      pf.style.visibility = ''
      band = wantEnd ? Infinity : 0
      if (by) enter(by)
      send({ type: 'shown' })
      report()
    }
    // Pictures and fonts move the lines: the place is found once they are there, or
    // after a moment.
    pf.style.visibility = 'hidden'
    Promise.race([Promise.all([...waiting, document.fonts.ready]), new Promise((r) => setTimeout(r, 1500))]).then(settle)
    Promise.all(waiting).then(() => ready && relayout())
  }

  // In French, a guillemet or a mark never stands alone on its line. One space for another:
  // the places in the text stay the same.
  function hold(node) {
    if (!/^fr/i.test(root.lang)) return
    const s = node.data
    const held = s.replace(/[ \n](?=[»:;?!])/g, '\u00a0').replace(/«[ \n]/g, '«\u00a0')
    if (held !== s) node.data = held
  }

  // The new chapter comes from the side one turned to; the old one goes by the other.
  function enter(by) {
    const x = by * (rtl ? -1 : 1) * wide()
    const how = { duration: 280, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' }
    if (!ghost) {
      pf.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 220, easing: 'ease-out' })
      return
    }
    const old = ghost
    const from = new DOMMatrixReadOnly(getComputedStyle(old).transform).m41
    const away = old.home // where that page stood before a finger moved it
    pf.animate([{ transform: `translate3d(${shift() + x + (from - away)}px, 0, 0)` }, { transform: `translate3d(${shift()}px, 0, 0)` }], how)
    old.animate([{ transform: `translate3d(${from}px, 0, 0)` }, { transform: `translate3d(${away - x}px, 0, 0)` }], { ...how, fill: 'forwards' }).finished.then(
      () => old.remove(),
      () => old.remove(),
    )
  }

  function anchorOffset(anchor) {
    const e = pf.querySelector(`[id="${CSS.escape('b-' + anchor)}"]`)
    if (!e) return 0
    for (const n of nodes) {
      const c = e.compareDocumentPosition(n.node)
      if (c & (Node.DOCUMENT_POSITION_FOLLOWING | Node.DOCUMENT_POSITION_CONTAINED_BY)) return n.at
    }
    return length
  }

  // ---------- layout ----------

  function apply(s) {
    settings = s
    const set = (k, v) => root.style.setProperty(k, v)
    set('--pf-paper', s.paper)
    set('--pf-ink', s.ink)
    set('--pf-soft', s.soft)
    set('--pf-accent', s.accent)
    set('--pf-line', s.line)
    set('--pf-family', s.family || 'serif')
    set('--pf-side', s.side + 'px')
    set('--pf-top', s.top + 'px')
    set('--pf-columns', s.columns)
    root.style.fontSize = s.size + 'px'
    root.style.colorScheme = s.dark ? 'dark' : 'light'
    root.classList.toggle('pf-font', Boolean(s.family))
    root.classList.toggle('pf-line', Boolean(s.forceLine))
    root.classList.toggle('pf-align', s.align === 'start')
    root.classList.toggle('pf-justify', s.align === 'justify')
    root.classList.toggle('pf-theme', Boolean(s.recolor))
    root.classList.toggle('pf-airy', Boolean(s.airy))
    ruler.hidden = !ruled()
    roll()
    next.textContent = s.nextLabel || ''
  }

  // ---------- the reading ruler, the page that runs by itself ----------

  const ruler = document.getElementById('pf-ruler')
  let band = 0 // the first of the lines in the light
  let eye = 0.4 // how far down the screen the light stays while the text scrolls
  let seenLines = null // the lines of the page shown, once looked for
  const ruled = () => Boolean(settings.ruler) && !fixed

  // Where each line of the page is: what stands side by side is one line.
  function linesShown() {
    if (seenLines) return seenLines
    const until = offsetBeyond()
    const slide = shift() - currentShift() // the page may still be on its way
    const all = []
    for (const n of nodes) {
      if (n.at + n.node.data.length <= place) continue
      if (n.at >= until) break
      range.selectNodeContents(n.node)
      for (const r of range.getClientRects()) {
        const x = (r.left + r.right) / 2 + slide
        if (r.height > 0 && r.width > 0 && x > 0 && x < innerWidth && r.bottom > 0 && r.top < innerHeight) all.push({ top: r.top, bottom: r.bottom })
      }
    }
    all.sort((p, q) => p.top - q.top)
    const out = []
    for (const r of all) {
      const last = out[out.length - 1]
      const middle = (r.top + r.bottom) / 2
      if (last && (middle < last.bottom || (last.top + last.bottom) / 2 > r.top)) last.bottom = Math.max(last.bottom, r.bottom)
      else out.push(r)
    }
    return (seenLines = out)
  }

  // Whether there were lines left to light on this page.
  function rule(to) {
    const pad = settings.size * 0.2
    const put = (top, tall) => {
      ruler.style.height = tall + 'px'
      ruler.style.transform = `translateY(${top}px)`
    }
    if (!settings.paged) {
      const tall = Math.round(settings.size * settings.line * 3)
      put(Math.min(innerHeight - tall, Math.max(0, innerHeight * eye - tall / 2)), tall)
      return false
    }
    const lines = linesShown()
    ruler.hidden = !lines.length
    if (!lines.length) return false
    band = Math.min(Math.floor((lines.length - 1) / 3) * 3, Math.max(0, to))
    const last = lines[Math.min(lines.length - 1, band + 2)]
    put(lines[band].top - pad, last.bottom - lines[band].top + 2 * pad)
    return band === to
  }
  function ruleAt(y) {
    eye = y / innerHeight
    if (!settings.paged) return rule(0)
    const lines = linesShown()
    let near = 0
    lines.forEach((l, i) => {
      if (Math.abs((l.top + l.bottom) / 2 - y) < Math.abs((lines[near].top + lines[near].bottom) / 2 - y)) near = i
    })
    // Not by threes under a hand: the line pointed at stays in the middle.
    const to = Math.max(0, Math.min(lines.length - 3, near - 1))
    if (lines.length) {
      rule(to)
      if (band !== to) {
        band = to
        ruler.style.height = lines[Math.min(lines.length - 1, to + 2)].bottom - lines[to].top + settings.size * 0.4 + 'px'
        ruler.style.transform = `translateY(${lines[to].top - settings.size * 0.2}px)`
      }
    }
  }

  let rolling = 0
  let rolled = 0 // the part of a pixel the screen cannot show yet
  function roll() {
    cancelAnimationFrame(rolling)
    rolling = 0
    if (!settings.auto || settings.paged || fixed) return
    let before = 0
    let told = 0
    let ended = 0
    const go = (t) => {
      rolling = requestAnimationFrame(go)
      const ms = before ? Math.min(100, t - before) : 0
      before = t
      if (!ready || held || touching || selecting()) return
      const max = root.scrollHeight - innerHeight
      if (scrollY >= max - 1) {
        // The last lines are read too, then comes the next chapter.
        ended += ms
        if (ended > 6000 && !edges.last) {
          ended = 0
          send({ type: 'edge', by: 1 })
        }
        return
      }
      ended = 0
      rolled += (((root.scrollHeight / Math.max(1, length)) * settings.auto) / 1000) * ms
      // As finely as the screen can show it.
      const whole = Math.floor(rolled * devicePixelRatio) / devicePixelRatio
      if (whole <= 0) return
      rolled -= whole
      scrollTo(0, scrollY + whole)
      if (t - told > 2000) {
        told = t
        report()
      }
    }
    rolling = requestAnimationFrame(go)
  }

  function layout(toEnd) {
    root.classList.remove('pf-moving')
    const paged = settings.paged && !fixed
    root.classList.toggle('pf-paged', paged)
    root.classList.toggle('pf-scroll', !settings.paged && !fixed)
    root.classList.toggle('pf-fixed', Boolean(fixed))
    root.style.setProperty('--pf-tall', Math.max(120, innerHeight - 2 * settings.top) + 'px')
    pf.style.transform = pf.style.width = pf.style.height = ''
    next.hidden = !settings.hasNext
    scrollTo(0, 0)
    if (fixed) {
      const k = Math.min(innerWidth / fixed.width, innerHeight / fixed.height)
      pf.style.width = fixed.width + 'px'
      pf.style.height = fixed.height + 'px'
      pf.style.transform = `scale(${k}) translate(-50%, -50%)`
      page = 0
      pages = 1
      return
    }
    if (paged) {
      // The last column ends without its gap.
      pages = Math.max(1, Math.ceil((pf.scrollWidth + 2 * settings.side) / wide() - 0.02))
      page = toEnd ? pages - 1 : pageOfOffset(place)
      turn(false)
      return
    }
    pages = 1
    page = 0
    if (toEnd) scrollTo(0, root.scrollHeight)
    else if (place > 0) scrollTo(0, Math.max(0, topOfOffset(place) - settings.top))
  }

  let relaying = 0
  function relayout() {
    cancelAnimationFrame(relaying)
    relaying = requestAnimationFrame(() => {
      layout(false)
      report()
    })
  }

  const shift = () => (rtl ? 1 : -1) * page * wide()
  function turn(animate) {
    const moving = animate && !calm() && settings.turn !== 'none'
    root.classList.toggle('pf-moving', moving && settings.turn !== 'fade')
    if (moving && settings.turn === 'fade') pf.animate([{ opacity: 0.1 }, { opacity: 1 }], { duration: 200, easing: 'ease-out' })
    pf.style.transform = `translate3d(${shift()}px, 0, 0)`
  }

  // ---------- places ----------

  function rectAt(offset) {
    let lo = 0
    let hi = nodes.length - 1
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1
      if (nodes[mid].at <= offset) lo = mid
      else hi = mid - 1
    }
    for (let i = lo; i < nodes.length; i++) {
      const n = nodes[i]
      const from = i === lo ? Math.min(Math.max(0, offset - n.at), Math.max(0, n.node.data.length - 1)) : 0
      const r = rectIn(n.node, from)
      if (r) return r
    }
    return null
  }

  const range = document.createRange()
  function rectIn(node, from) {
    if (!node.data.length) return null
    range.setStart(node, from)
    range.setEnd(node, Math.min(from + 1, node.data.length))
    const r = range.getClientRects()
    for (const x of r) if (x.height > 0) return x
    return null
  }

  // The page a point is on, whatever the page shown.
  const pageOfX = (x) => Math.floor((rtl ? wide() - x : x) / wide() + 0.001)
  function currentShift() {
    const t = getComputedStyle(pf).transform
    return t === 'none' ? 0 : new DOMMatrixReadOnly(t).m41
  }
  function pageOfRect(r) {
    const moved = currentShift()
    return Math.min(pages - 1, Math.max(0, pageOfX((r.left + r.right) / 2 - moved)))
  }
  function pageOfOffset(offset) {
    if (offset <= 0) return 0
    const r = rectAt(offset)
    return r ? pageOfRect(r) : offset >= length ? pages - 1 : 0
  }
  function topOfOffset(offset) {
    const r = rectAt(offset)
    return r ? r.top + scrollY : 0
  }

  function offsetShown() {
    if (fixed || !nodes.length || (settings.paged ? page === 0 : scrollY < 4)) return 0
    return firstFrom(settings.paged ? (r) => pageOfRect(r) < page : (r) => r.bottom < settings.top * 0.5 + 8)
  }

  // Where the next page starts: what is before is on this one.
  function offsetBeyond() {
    if (fixed || !nodes.length || (settings.paged && page >= pages - 1)) return length + 1
    return firstFrom(settings.paged ? (r) => pageOfRect(r) <= page : (r) => r.top < innerHeight)
  }

  // The first letter past those that are before, found by halves: lines follow the order
  // of the text.
  function firstFrom(before) {
    let lo = 0
    let hi = nodes.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      let i = mid
      let r = null
      while (i < hi && !(r = rectIn(nodes[i].node, nodes[i].node.data.length - 1))) i++
      if (r && before(r)) lo = i + 1
      else hi = mid
    }
    while (lo < nodes.length && !rectIn(nodes[lo].node, nodes[lo].node.data.length - 1)) lo++
    if (lo >= nodes.length) return length
    const { node, at } = nodes[lo]
    let a = 0
    let b = node.data.length - 1
    while (a < b) {
      const mid = (a + b) >> 1
      const r = rectIn(node, mid)
      if (r && before(r)) a = mid + 1
      else b = mid
    }
    return at + a
  }

  function textAt(offset, size) {
    let out = ''
    for (const n of nodes) {
      if (n.at + n.node.data.length <= offset) continue
      out += n.node.data.slice(Math.max(0, offset - n.at)) + ' '
      if (out.length > size) break
    }
    return out.replace(/\s+/g, ' ').trim().slice(0, size)
  }

  function report() {
    if (!ready) return
    const end = settings.paged || fixed ? page >= pages - 1 : scrollY + innerHeight >= root.scrollHeight - 4
    place = offsetShown()
    seenLines = null
    if (ruled()) rule(band)
    let shownPages = pages
    let shownPage = page
    if (!settings.paged && !fixed) {
      shownPages = Math.max(1, Math.ceil(root.scrollHeight / innerHeight))
      shownPage = Math.min(shownPages - 1, Math.round(scrollY / innerHeight))
    }
    send({ type: 'place', offset: place, page: shownPage, pages: shownPages, start: settings.paged || fixed ? page === 0 : scrollY < 4, end, until: offsetBeyond(), text: textAt(place, 120) })
  }

  // ---------- moving ----------

  /** Turns the page; `line`: moves the ruler first, when there is one. */
  function step(by, line) {
    if (!ready) return
    if (line && ruled() && settings.paged && linesShown().length) {
      const from = band
      rule(band + 3 * by)
      if (band !== from) return
    }
    band = by > 0 ? 0 : Infinity
    if (settings.paged || fixed) {
      const to = page + by
      if (to < 0 || to >= pages) return send({ type: 'edge', by })
      page = to
      turn(true)
      return report()
    }
    const max = root.scrollHeight - innerHeight
    if ((by > 0 && scrollY >= max - 4) || (by < 0 && scrollY <= 4)) return send({ type: 'edge', by })
    scrollBy({ top: by * (innerHeight - 80), behavior: calm() ? 'auto' : 'smooth' })
  }

  function goTo(at) {
    const offset = at.anchor ? anchorOffset(at.anchor) : at.end ? length : at.offset || 0
    place = offset
    if (settings.paged && !fixed) {
      page = pageOfOffset(offset)
      turn(true)
    } else if (!fixed) {
      scrollTo({ top: Math.max(0, topOfOffset(offset) - innerHeight / 4), behavior: 'auto' })
    }
    band = 0
    report()
    if (ruled() && settings.paged && offset > place) {
      const r = rectAt(offset)
      if (r) ruleAt((r.top + r.bottom) / 2)
    }
  }

  // ---------- passages found ----------

  function rangeOf(offset, size) {
    const r = document.createRange()
    let from = null
    for (const n of nodes) {
      const stop = n.at + n.node.data.length
      if (!from && offset < stop) {
        r.setStart(n.node, offset - n.at)
        from = n
      }
      if (from && offset + size <= stop) {
        r.setEnd(n.node, offset + size - n.at)
        return r
      }
    }
    return null
  }

  // Painted over the text, never written in it: the offsets stay those of the server.
  function brush(name, passages, priority) {
    if (!('highlights' in CSS) || typeof Highlight === 'undefined') return
    const h = new Highlight(...passages.map((p) => rangeOf(p.offset, p.length)).filter(Boolean))
    h.priority = priority
    CSS.highlights.set(name, h)
  }

  function highlight(found, current) {
    brush('pf-found', found, 3)
    brush('pf-current', current ? [current] : [], 4)
  }

  // ---------- passages highlighted, notes, pictures ----------

  function paint() {
    for (const c of ['yellow', 'green', 'blue', 'pink']) brush('pf-' + c, marks.filter((m) => m.color === c), 0)
    brush('pf-noted', marks.filter((m) => m.noted), 1)
  }

  // Where a passage shows, for what the interface puts beside it.
  function boxOf(rects) {
    const seen = [...rects].filter((r) => r.width > 0 && r.right > 0 && r.left < innerWidth && r.bottom > 0 && r.top < innerHeight)
    if (!seen.length) return null
    // Over two pages side by side, beside its last lines.
    const last = seen[seen.length - 1]
    const near = seen.filter((r) => Math.abs(r.left - last.left) < innerWidth / Math.max(2, settings.columns * 2))
    const left = Math.min(...near.map((r) => r.left))
    const right = Math.max(...near.map((r) => r.right))
    const top = Math.min(...near.map((r) => r.top))
    return { left, top, width: right - left, height: Math.max(...near.map((r) => r.bottom)) - top }
  }

  function markAt(x, y) {
    for (let i = marks.length - 1; i >= 0; i--) {
      const r = rangeOf(marks[i].offset, marks[i].length)
      const rects = r ? [...r.getClientRects()] : []
      if (rects.some((b) => x >= b.left - 2 && x <= b.right + 2 && y >= b.top - 3 && y <= b.bottom + 3)) return { id: marks[i].id, box: boxOf(rects) }
    }
    return null
  }

  // A call to a note: said so by the book, or a number, a star, a letter raised above the line.
  function callsNote(a) {
    if (!a.dataset.anchor || /footnote|endnote/.test((a.closest('[data-type]') || a).dataset.type || '')) return false
    if (/noteref/.test(a.dataset.type || '')) return true
    const said = a.textContent.trim()
    if (!/^[[(]?(\d{1,4}|[*†‡§]{1,3}|[a-z])[\])]?$/i.test(said)) return false
    if (a.closest('sup') || a.querySelector('sup')) return true
    return ['super', 'text-top', 'top'].includes(getComputedStyle(a).verticalAlign)
  }

  // What a call to a note points to, as plain words; nothing when it is no short note. The site
  // reads it itself (noteText.ts); an application has no HTML of its own.
  function noteWords(html, anchor) {
    const at = new DOMParser().parseFromString(html, 'text/html').querySelector(`[id="${CSS.escape('b-' + anchor)}"]`)
    const said = (e) => (e ? e.textContent : '').replace(/\s+/g, ' ').trim()
    let e = at && (at.closest('li, aside, dd, p, td, blockquote') || at)
    // The number alone, its words beside it.
    if (e && said(e).length < 6) e = said(e.nextElementSibling) ? e.nextElementSibling : e.parentElement
    const text = said(e).replace(/\s*[↩↑⏎]\uFE0E?\s*$/, '')
    return text.length > 1 && text.length <= 2500 ? text : ''
  }

  let selected = false
  let choosing = 0
  function selection() {
    const s = getSelection()
    if (!s || s.isCollapsed || !s.rangeCount || !pf.contains(s.anchorNode)) {
      if (selected) send({ type: 'selection', length: 0 })
      selected = false
      return
    }
    const r = s.getRangeAt(0)
    let from = -1
    let to = -1
    for (const { node, at } of nodes) {
      if (!r.intersectsNode(node)) {
        if (from >= 0) break
        continue
      }
      if (from < 0) from = at + (r.startContainer === node ? r.startOffset : 0)
      to = at + (r.endContainer === node ? r.endOffset : node.data.length)
    }
    const text = s.toString().replace(/\s+/g, ' ').trim()
    const box = boxOf(r.getClientRects())
    if (from < 0 || to <= from || !text || !box) return
    selected = true
    send({ type: 'selection', offset: from, length: to - from, text: text.slice(0, 4000), box })
  }
  document.addEventListener('selectionchange', () => {
    clearTimeout(choosing)
    choosing = setTimeout(selection, held ? 700 : 220)
  })
  let held = false // a button or a finger still down: the choice is not made yet
  let hadSelection = false
  addEventListener('pointerdown', () => {
    held = true
    hadSelection = selected
  }, { passive: true })
  for (const over of ['pointerup', 'pointercancel']) {
    addEventListener(over, () => {
      held = false
      clearTimeout(choosing)
      choosing = setTimeout(selection, 60)
    }, { passive: true })
  }

  // ---------- reading aloud ----------

  const BLOCKS = 'p, li, h1, h2, h3, h4, h5, h6, dd, dt, blockquote, figcaption, td, th, pre, section, article, div'

  /** The sentences of the chapter, each where it stands in the text. */
  function sentences() {
    const out = []
    const cut = typeof Intl !== 'undefined' && Intl.Segmenter ? new Intl.Segmenter(root.lang || undefined, { granularity: 'sentence' }) : null
    const push = (text, at) => {
      if (/[\p{L}\p{N}]/u.test(text)) out.push({ offset: at + (text.length - text.trimStart().length), length: text.trim().length, text: text.replace(/\s+/g, ' ').trim() })
    }
    const flush = (text, at) => {
      if (cut) for (const p of cut.segment(text)) push(p.segment, at + p.index)
      else push(text, at)
    }
    let block = null
    let text = ''
    let at = 0
    for (const n of nodes) {
      const e = n.node.parentElement
      const b = e.closest(BLOCKS)
      if (b !== block) {
        flush(text, at)
        text = ''
        at = n.at
        block = b
      }
      // A call to a note is not read in the middle of a sentence.
      const a = e.closest('a[data-chapter]')
      text += a && callsNote(a) ? ' '.repeat(n.node.data.length) : n.node.data
    }
    flush(text, at)
    return out
  }

  function speak(passage) {
    brush('pf-spoken', passage ? [passage] : [], 2)
    if (!passage || !ready) return
    if (settings.paged && !fixed) {
      const to = pageOfOffset(passage.offset)
      if (to === page) return
      page = to
      turn(true)
      report()
    } else if (!fixed) {
      const r = rectAt(passage.offset)
      if (r && (r.top < settings.top || r.bottom > innerHeight - 60)) scrollTo({ top: Math.max(0, r.top + scrollY - innerHeight / 4), behavior: calm() ? 'auto' : 'smooth' })
    }
  }

  // ---------- fingers, mouse, keys ----------

  const selecting = () => {
    const s = getSelection()
    return s && !s.isCollapsed
  }

  document.addEventListener('click', (e) => {
    const a = e.target.closest && e.target.closest('a')
    if (a) {
      e.preventDefault()
      if (a.dataset.external) send({ type: 'external', url: a.dataset.external })
      else if (a.dataset.chapter) send({ type: callsNote(a) ? 'note' : 'link', chapter: Number(a.dataset.chapter), anchor: a.dataset.anchor || '', box: boxOf(a.getClientRects()) })
      return
    }
    if (e.target.closest && e.target.closest('#pf-next')) return send({ type: 'edge', by: 1 })
    if (selecting() || moved) return
    if (hadSelection) return // the tap that lets a selection go does nothing else
    const mark = markAt(e.clientX, e.clientY)
    if (mark) return send({ type: 'mark', ...mark })
    const x = e.clientX / innerWidth
    const img = e.target.closest && e.target.closest('img[data-res]')
    if (img && img.clientWidth > 90 && (img.clientWidth < innerWidth * 0.6 || (x > 0.3 && x < 0.7))) return send({ type: 'picture', id: Number(img.dataset.res), alt: img.alt || '' })
    const side = settings.paged || fixed ? (x < 0.3 ? -1 : x > 0.7 ? 1 : 0) : 0
    if (side) step(settings.oneHand ? 1 : rtl ? -side : side, true)
    else send({ type: 'tap' })
  })

  let from = null
  let moved = false
  let touching = false
  let dimming = null // a finger going up or down along the left edge
  let pull = null // a finger that goes on past the end of a chapter
  addEventListener('touchstart', (e) => {
    moved = false
    touching = true
    const t = e.touches[0]
    pull = e.touches.length === 1 && !settings.paged && !fixed && ready ? { y: t.clientY, by: atEnd(1) ? 1 : atEnd(-1) ? -1 : 0 } : null
    dimming = null
    from = e.touches.length === 1 && settings.paged && !fixed && ready && !(visualViewport && visualViewport.scale > 1.05) ? { x: e.touches[0].clientX, y: e.touches[0].clientY, t: e.timeStamp } : null
  }, { passive: true })
  addEventListener('touchmove', (e) => {
    if (dimming) {
      e.preventDefault()
      const y = e.touches[0].clientY
      send({ type: 'bright', by: (dimming.y - y) / innerHeight })
      dimming.y = y
      return
    }
    if (!from) return
    if (e.touches.length > 1 || selecting()) return drop()
    const dx = e.touches[0].clientX - from.x
    const dy = e.touches[0].clientY - from.y
    if (!moved && Math.abs(dx) < 10 && Math.abs(dy) < 14) return
    if (!moved && Math.abs(dy) > Math.abs(dx)) {
      if (from.x < innerWidth * 0.14 && e.touches.length === 1) {
        dimming = { y: e.touches[0].clientY }
        moved = true
        e.preventDefault()
        from = null
        return
      }
      return drop()
    }
    moved = true
    e.preventDefault()
    if (calm()) return
    const forward = rtl ? dx > 0 : dx < 0
    // Past the last page of a chapter comes the next one: only the ends of the book hold back.
    const stuck = forward ? page >= pages - 1 && edges.last : page <= 0 && edges.first
    root.classList.remove('pf-moving')
    pf.style.transform = `translate3d(${shift() + (stuck ? dx / 4 : dx)}px, 0, 0)`
  }, { passive: false })
  addEventListener('touchend', (e) => {
    touching = e.touches.length > 0
    dimming = null
    if (pull && pull.by && pull.by * (pull.y - e.changedTouches[0].clientY) > 90 && !selecting()) onward(pull.by)
    pull = null
    if (!from || !moved) return
    const dx = e.changedTouches[0].clientX - from.x
    const fast = Math.abs(dx) / Math.max(1, e.timeStamp - from.t) > 0.35
    from = null
    if (Math.abs(dx) > innerWidth * 0.22 || (fast && Math.abs(dx) > 24)) {
      const by = (rtl ? dx > 0 : dx < 0) ? 1 : -1
      if ((page + by < 0 && edges.first) || (page + by >= pages && edges.last)) turn(true)
      step(by)
    } else turn(true)
  })
  const atEnd = (by) => (by > 0 ? scrollY >= root.scrollHeight - innerHeight - 3 : scrollY <= 3)
  let gone = 0
  /** Scrolling on past the end of a chapter: the one after, or the one before. */
  function onward(by) {
    if ((by > 0 && edges.last) || (by < 0 && edges.first) || performance.now() - gone < 900) return
    gone = performance.now()
    send({ type: 'edge', by })
  }
  function drop() {
    touching = false
    dimming = null
    from = null
    if (moved) turn(true)
  }
  addEventListener('touchcancel', drop)

  let wheel = 0
  let pushed = { by: 0, sum: 0, at: 0, since: 0 }
  addEventListener('wheel', (e) => {
    if (e.ctrlKey) return
    const now = e.timeStamp
    if (!(settings.paged || fixed)) {
      const by = Math.sign(e.deltaY)
      if (!by || !atEnd(by)) {
        pushed = { by: 0, sum: 0, at: now, since: now }
        return
      }
      // Pushed on for a while at the very end, not merely carried there.
      if (pushed.by !== by || now - pushed.at > 700) pushed = { by, sum: 0, at: now, since: now }
      pushed.sum += Math.abs(e.deltaY)
      pushed.at = now
      if (pushed.sum > 240 && now - pushed.since > 250) {
        pushed = { by: 0, sum: 0, at: now, since: now }
        onward(by)
      }
      return
    }
    if (now - wheel < 350 || Math.max(Math.abs(e.deltaX), Math.abs(e.deltaY)) < 12) return
    wheel = now
    step((Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY) > 0 ? 1 : -1)
  }, { passive: true })

  addEventListener('keydown', (e) => {
    if (e.altKey || e.metaKey || (e.ctrlKey && e.key.toLowerCase() !== 'f')) return
    const paged = settings.paged || fixed
    const native = !paged && ['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(e.key)
    if (e.key === 'Tab' || native || ((e.key === 'Enter' || e.key === ' ') && e.target.closest && e.target.closest('a, button'))) return
    if (['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', ' ', 'Home', 'End', 'Escape', '+', '-', '='].includes(e.key) || /^[a-z?/]$/i.test(e.key)) {
      e.preventDefault()
      send({ type: 'key', key: e.key, shift: e.shiftKey, ctrl: e.ctrlKey })
    }
  })

  let resting = 0
  // A real mouse only: a tap sends the same moves once it is over.
  addEventListener('pointermove', (e) => {
    if (e.pointerType === 'mouse' && ruled() && ready) ruleAt(e.clientY)
  }, { passive: true })
  addEventListener('mousemove', () => {
    root.classList.remove('pf-resting')
    clearTimeout(resting)
    resting = setTimeout(() => root.classList.add('pf-resting'), 2500)
  }, { passive: true })

  // A screen reader or the Tab key brings what is on another page into view by
  // scrolling: the page follows instead.
  addEventListener('scroll', () => {
    if (!settings.paged || fixed) {
      clearTimeout(timer)
      timer = setTimeout(report, 120)
      return
    }
    if (root.scrollLeft || root.scrollTop) root.scrollTo(0, 0)
  }, { passive: true })
  document.addEventListener('focusin', (e) => {
    const view = document.getElementById('pf-view')
    view.scrollLeft = 0
    if (!settings.paged || fixed || !ready || !pf.contains(e.target)) return
    const r = e.target.getClientRects()[0]
    if (!r) return
    const to = pageOfRect(r)
    if (to !== page) {
      page = to
      turn(false)
      report()
    }
  })

  let width = innerWidth
  let height = innerHeight
  addEventListener('resize', () => {
    if (!ready || (innerWidth === width && innerHeight === height)) return
    width = innerWidth
    height = innerHeight
    relayout()
  })

  // ---------- messages ----------

  const orders = {
    settings: (m) => {
      apply(m.settings)
      if (ready) relayout()
    },
    show: (m) => {
      try {
        show(m.chapter)
      } catch {
        send({ type: 'failed' }) // said, rather than opening for ever
      }
    },
    step: (m) => step(m.by, m.line === true),
    go: (m) => ready && goTo(m.at),
    highlight: (m) => highlight(m.found, m.current),
    marks: (m) => {
      marks = m.marks
      paint()
    },
    unselect: () => {
      const s = getSelection()
      if (s) s.removeAllRanges()
    },
    sentences: () => send({ type: 'sentences', list: ready ? sentences() : [] }),
    speak: (m) => speak(m.passage),
    footnote: (m) => send({ type: 'footnote', text: noteWords(m.html, m.anchor) }),
    focus: () => {
      pf.tabIndex = -1
      pf.focus({ preventScroll: true })
    },
  }
  addEventListener('message', (e) => {
    if (port || (alone ? e.source : e.source !== parent) || !e.ports[0]) return
    port = e.ports[0]
    port.onmessage = (m) => {
      const order = alone ? JSON.parse(m.data) : m.data
      if (orders[order.type]) orders[order.type](order)
    }
    send({ type: 'ready' })
  })
  if (!alone) parent.postMessage({ type: 'pf-frame' }, '*')
})()
