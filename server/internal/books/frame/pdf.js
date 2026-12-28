/*
 * A PDF, in its closed page (ADR 0073). The library that reads and draws it, PDF.js,
 * comes in a message and runs here, from blobs: no network, no session, an origin of its
 * own. The file comes in pieces, as they are asked for. Its JavaScript is never run: the
 * part of PDF.js that could is not even handed over. Nothing of the file reaches the
 * page as HTML: canvases, words set as text, and links told to the interface.
 */
(() => {
  'use strict'
  const root = document.documentElement
  const view = document.getElementById('pf-view')
  const REAL = 96 / 72 // pixels of the screen to a point of the page, at 100 %
  const MOST = 16_000_000 // pixels of one canvas: more, and a phone draws nothing
  const HITS = 200
  let port = null
  let lib = null
  let doc = null
  let settings = null
  let count = 0
  let current = null // the leaf on the screen
  let wanted = 0 // the first page of the leaf asked for last
  let turns = 0
  let shown = 0
  let marks = { found: [], current: null }
  let unlock = null
  let transport = null
  let range = null
  const leaves = new Map() // by first page: the one read, its neighbours
  const texts = new Map()
  const aids = new Map()

  const send = (m, move) => port && port.postMessage(m, move || [])
  const calm = () => settings.turn === 'none' || matchMedia('(prefers-reduced-motion: reduce)').matches
  const later = (ms) => new Promise((done) => setTimeout(done, ms))
  const within = (n, lo, hi) => Math.min(hi, Math.max(lo, n))

  // ---------- which pages go together ----------

  /** Two pages, where a whole page leaves room for another beside it. */
  const paired = () => settings.spread && settings.fit === 'page' && count > 1 && innerWidth >= 1000 && innerWidth > innerHeight * 1.25
  let two = false
  const head = (n) => (two ? n - (n % 2) : n)
  const members = (first) => (two && first + 1 < count ? [first, first + 1] : [first])

  // ---------- one leaf ----------

  function sheet(n, page) {
    const el = document.createElement('div')
    el.className = 'pf-sheet'
    el.setAttribute('role', 'group')
    el.setAttribute('aria-label', settings.pageLabel.replace('%', String(n + 1)))
    const base = page.getViewport({ scale: 1 })
    return { n, page, el, base, canvas: null, task: null, scale: 0, words: null, dead: false }
  }

  function leafOf(first) {
    let leaf = leaves.get(first)
    if (leaf) return leaf.ready
    const el = document.createElement('div')
    el.className = 'pf-leaf'
    el.tabIndex = -1
    const pair = document.createElement('div')
    pair.className = 'pf-pair'
    el.append(pair)
    leaf = { first, el, pair, sheets: [], scale: 0, drawn: Promise.resolve(), dead: false }
    leaf.ready = Promise.all(members(first).map((n) => doc.getPage(n + 1).then((p) => sheet(n, p)))).then((sheets) => {
      leaf.sheets = sheets
      pair.append(...sheets.map((s) => s.el))
      if (!leaf.dead) fit(leaf)
      return leaf
    })
    leaf.ready.catch(() => leaves.get(first) === leaf && leaves.delete(first))
    leaves.set(first, leaf)
    return leaf.ready
  }

  function drop(leaf) {
    leaf.dead = true
    if (leaves.get(leaf.first) === leaf) leaves.delete(leaf.first) // another may have its place already
    for (const s of leaf.sheets) {
      s.dead = true
      if (s.task) s.task.cancel()
      if (s.canvas) s.canvas.width = s.canvas.height = 0 // its memory, at once
    }
    leaf.el.remove()
  }

  const bar = (() => {
    const d = document.createElement('div')
    d.style.cssText = 'position:absolute;visibility:hidden;overflow:scroll;width:60px;height:60px'
    document.body.append(d)
    const w = 60 - d.clientWidth
    d.remove()
    return w
  })()

  /** Lays the leaf out for this screen, then draws it. */
  function fit(leaf) {
    const pad = innerWidth < 700 ? 0 : 14
    const w = leaf.sheets.reduce((a, s) => a + s.base.width, 0)
    const h = Math.max(...leaf.sheets.map((s) => s.base.height))
    const roomW = innerWidth - 2 * pad - (leaf.sheets.length - 1) * 3
    const roomH = innerHeight - 2 * pad
    let scale = settings.zoom * REAL
    if (settings.fit === 'page') scale = Math.min(roomW / w, roomH / h)
    if (settings.fit === 'width') scale = h * (roomW / w) > roomH ? (roomW - bar) / w : roomW / w
    leaf.scale = scale = Math.max(0.05, scale)
    leaf.pair.style.setProperty('--pf-pad', `${pad}px`)
    leaf.el.classList.toggle('pf-wide', w * scale > roomW + 2)
    for (const s of leaf.sheets) {
      s.el.style.width = `${Math.floor(s.base.width * scale)}px`
      s.el.style.height = `${Math.floor(s.base.height * scale)}px`
      s.el.style.setProperty('--total-scale-factor', String(scale))
    }
    leaf.drawn = Promise.all(leaf.sheets.map((s) => draw(s, scale)))
  }

  async function draw(s, scale) {
    let ratio = Math.min(3, devicePixelRatio || 1)
    const area = s.base.width * s.base.height * scale * scale
    if (area * ratio * ratio > MOST) ratio = Math.sqrt(MOST / area)
    if (s.canvas && s.scale === scale * ratio) return
    if (s.task) s.task.cancel()
    const viewport = s.page.getViewport({ scale: scale * ratio })
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.floor(viewport.width))
    canvas.height = Math.max(1, Math.floor(viewport.height))
    canvas.setAttribute('aria-hidden', 'true')
    const task = (s.task = s.page.render({ canvas, viewport }))
    try {
      await task.promise
    } catch {
      return // given up for another size, or a page that cannot be drawn: it stays blank
    } finally {
      if (s.task === task) s.task = null
    }
    if (s.dead) return
    // The one drawn at another size stood in until now.
    if (s.canvas) {
      canvas.style.animation = 'none'
      s.canvas.replaceWith(canvas)
      s.canvas.width = 0
    } else s.el.prepend(canvas)
    s.canvas = canvas
    s.scale = scale * ratio
    if (!s.words) s.words = write(s).catch(() => {})
  }

  /** The words and the links, over the page. Sized by the scale in the style: laid once. */
  async function write(s) {
    const content = await s.page.getTextContent()
    if (s.dead) return
    const box = document.createElement('div')
    box.className = 'textLayer'
    s.el.append(box)
    const layer = new lib.TextLayer({ textContentSource: content, container: box, viewport: s.page.getViewport({ scale: 1 }) })
    await layer.render()
    const hold = document.createElement('div')
    hold.className = 'pf-hold'
    box.append(hold)
    const { text, starts } = join(content.items)
    if (!texts.has(s.n)) texts.set(s.n, text)
    s.spans = layer.textDivs
    s.starts = starts
    if (current && current.sheets.includes(s)) paint()
    const links = (await s.page.getAnnotations()).filter((a) => a.subtype === 'Link' && (a.url || a.dest))
    if (s.dead || !links.length) return
    const over = document.createElement('div')
    over.className = 'pf-links'
    for (const a of links.slice(0, 500)) {
      const [x1, y1] = s.base.convertToViewportPoint(a.rect[0], a.rect[1])
      const [x2, y2] = s.base.convertToViewportPoint(a.rect[2], a.rect[3])
      const e = document.createElement('a')
      e.href = '#'
      e.setAttribute('aria-label', a.url ? String(a.url) : settings.linkLabel)
      e.style.cssText = `left:${(Math.min(x1, x2) / s.base.width) * 100}%;top:${(Math.min(y1, y2) / s.base.height) * 100}%;width:${(Math.abs(x2 - x1) / s.base.width) * 100}%;height:${(Math.abs(y2 - y1) / s.base.height) * 100}%`
      e.addEventListener('click', async (ev) => {
        ev.preventDefault()
        ev.stopPropagation()
        if (a.url) return send({ type: 'external', url: String(a.url) })
        const n = await pageOf(a.dest)
        if (n < 0) return
        send({ type: 'link' })
        show(n)
      })
      over.append(e)
    }
    s.el.append(over)
  }

  /** The page a place of the book is on, -1 when it leads nowhere. */
  async function pageOf(dest) {
    try {
      const to = typeof dest === 'string' ? await doc.getDestination(dest) : dest
      if (!Array.isArray(to)) return -1
      const n = to[0] && typeof to[0] === 'object' ? await doc.getPageIndex(to[0]) : to[0]
      return Number.isInteger(n) && n >= 0 && n < count ? n : -1
    } catch {
      return -1
    }
  }

  // ---------- from one leaf to the next ----------

  let moving = []
  function settle() {
    for (const m of moving) m()
    moving = []
  }

  /** `by`: turned from there, so it comes in from that side. `low`: read upwards, its foot first. */
  async function show(n, by = 0, low = false, from = 0) {
    const first = head(within(Math.floor(n) || 0, 0, count - 1))
    wanted = first
    const mine = ++turns
    let leaf
    try {
      leaf = await leafOf(first)
    } catch {
      if (mine === turns && !current) send({ type: 'failed' })
      return
    }
    // Drawn before it is seen when that is a matter of an instant.
    if (leaf !== current) await Promise.race([leaf.drawn, later(140)])
    if (mine < shown || leaf.dead) return
    shown = mine
    if (leaf !== current) swap(leaf, by, low, from)
    for (const l of [...leaves.values()]) if (Math.abs(l.first - wanted) > 2 && l !== current) drop(l)
    paint(true)
    report()
    leaf.drawn.then(() => {
      if (current !== leaf) return
      if (!opened) {
        opened = true
        send({ type: 'shown' })
        void outline()
      }
      // The neighbours wait drawn: turning the page is then immediate.
      for (const near of [next(first), previous(first)]) if (near >= 0 && near < count) leafOf(near).catch(() => {})
    })
  }
  let opened = false
  const next = (first) => first + members(first).length
  const previous = (first) => (first > 0 ? head(first - 1) : -1)

  function swap(leaf, by, low, from) {
    settle()
    const old = current
    current = leaf
    leaf.el.classList.remove('pf-gone')
    leaf.el.removeAttribute('aria-hidden')
    leaf.el.style.transform = ''
    if (!leaf.el.isConnected) view.append(leaf.el)
    leaf.el.scrollTop = low ? leaf.el.scrollHeight : 0
    leaf.el.scrollLeft = old && old.el.classList.contains('pf-wide') ? old.el.scrollLeft : (leaf.el.scrollWidth - leaf.el.clientWidth) / 2
    const had = old && old.el.contains(document.activeElement)
    if (had) leaf.el.focus({ preventScroll: true })
    if (!old) return
    old.el.classList.add('pf-gone')
    old.el.setAttribute('aria-hidden', 'true')
    const away = () => {
      old.el.style.transform = ''
      if (old !== current) old.el.remove()
    }
    if (!by || calm()) return away()
    const w = innerWidth
    const how = { duration: settings.turn === 'fade' ? 200 : 300, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' }
    const slide = (a, b) => [{ transform: `translate3d(${a}px, 0, 0)` }, { transform: `translate3d(${b}px, 0, 0)` }]
    const fade = settings.turn === 'fade' && !from
    const outs = old.el.animate(fade ? [{ opacity: 1 }, { opacity: 0 }] : slide(from, -by * w), how)
    const ins = leaf.el.animate(fade ? [{ opacity: 0 }, { opacity: 1 }] : slide(from + by * w, 0), how)
    old.el.style.transform = ''
    const end = () => {
      outs.cancel()
      ins.cancel()
      away()
    }
    moving = [end]
    ins.onfinish = () => {
      if (moving[0] === end) settle()
    }
  }

  const over = (el) => el.scrollHeight > el.clientHeight + 2
  const atEdge = (el, by) => (by > 0 ? el.scrollTop >= el.scrollHeight - el.clientHeight - 3 : el.scrollTop <= 3)

  /** `line`: the rest of a page taller than the screen comes first. */
  function step(by, line, from = 0) {
    if (!current) return
    const el = current.el
    if (line && wanted === current.first && over(el) && !atEdge(el, by)) {
      el.scrollBy({ top: by * el.clientHeight * 0.86, behavior: calm() ? 'auto' : 'smooth' })
      return
    }
    const to = by > 0 ? next(wanted) : previous(wanted)
    if (to >= count) send({ type: 'edge', by: 1 })
    else if (to >= 0) return show(to, by, by < 0 && !!line, from)
    if (from) back(from)
  }

  function report() {
    const last = next(current.first) - 1
    send({ type: 'place', first: current.first, last, zoom: current.scale / REAL })
  }

  // ---------- the screen changes, or the settings ----------

  let hold = null // a point of the page kept under the fingers while its size changes
  let waiting = 0
  function relay() {
    if (!doc || !current) return
    settle()
    const pairs = paired()
    if (pairs !== two) {
      const n = wanted
      two = pairs
      for (const l of [...leaves.values()]) if (l !== current) drop(l)
      const old = current
      leaves.delete(old.first)
      old.dead = true
      show(n).then(() => current !== old && drop(old))
      return
    }
    const el = current.el
    const box = current.pair.getBoundingClientRect()
    const p = hold || { x: innerWidth / 2, y: innerHeight / 2 }
    const at = { x: (p.x - box.left) / Math.max(1, box.width), y: (p.y - box.top) / Math.max(1, box.height) }
    current.pair.style.transform = ''
    for (const l of leaves.values()) if (l.sheets.length) fit(l)
    const now = current.pair.getBoundingClientRect()
    el.scrollLeft += now.left + at.x * now.width - p.x
    el.scrollTop += now.top + at.y * now.height - p.y
    hold = null
    report()
  }

  function apply(s) {
    const before = settings
    settings = s
    for (const [name, v] of [['paper', s.paper], ['ink', s.ink], ['soft', s.soft], ['accent', s.accent]]) root.style.setProperty(`--pf-${name}`, v)
    root.style.colorScheme = s.dark ? 'dark' : 'light'
    root.classList.toggle('pf-tint', s.tint)
    root.classList.toggle('pf-invert', s.invert)
    if (before && (before.fit !== s.fit || before.zoom !== s.zoom || before.spread !== s.spread)) relay()
  }
  addEventListener('resize', () => {
    clearTimeout(waiting)
    waiting = setTimeout(relay, 90)
  })

  // ---------- opening ----------

  async function open(m) {
    try {
      const url = (data) => URL.createObjectURL(new Blob([data], { type: 'text/javascript' }))
      lib = await import(url(m.library))
      lib.GlobalWorkerOptions.workerSrc = url(m.worker)
      // What a few PDFs need besides (letters of Asia, plain fonts, two kinds of pictures) is asked for by name.
      class Aids {
        fetch({ filename }) {
          return new Promise((done, fail) => {
            const name = String(filename)
            const waits = aids.get(name) || []
            aids.set(name, waits)
            waits.push((data) => (data ? done(new Uint8Array(data.slice(0))) : fail(new Error(name))))
            if (waits.length === 1) send({ type: 'aid', name })
          })
        }
      }
      if (!m.data) {
        range = new lib.PDFDataRangeTransport(m.length, new Uint8Array(m.first))
        range.requestDataRange = (begin, end) => send({ type: 'want', begin, end })
      }
      transport = lib.getDocument({
        ...(m.data ? { data: new Uint8Array(m.data) } : { range, rangeChunkSize: m.piece, disableStream: true, disableAutoFetch: true }),
        BinaryDataFactory: Aids,
        useWorkerFetch: false,
        useSystemFonts: false, // a plain font not carried by the file: ours, the same everywhere
        cMapUrl: 'aid/',
        standardFontDataUrl: 'aid/',
        wasmUrl: 'aid/',
        enableXfa: false,
        disableWorkerRendering: true,
        canvasMaxAreaInBytes: 4 * MOST,
        verbosity: 0,
      })
      transport.onPassword = (answer, why) => {
        unlock = answer
        send({ type: 'password', wrong: why === lib.PasswordResponses.INCORRECT_PASSWORD })
      }
      doc = await transport.promise
      count = doc.numPages
      two = paired()
      send({ type: 'opened', pages: count })
      await show(m.at)
    } catch {
      send({ type: 'failed' })
    }
  }

  /** The contents, as the file has them: titles and pages, nothing else. */
  async function outline() {
    let left = 2000
    const read = async (items, depth) => {
      const out = []
      for (const i of items || []) {
        if (left-- <= 0) break
        out.push({ title: String(i.title || '').replace(/\s+/g, ' ').trim().slice(0, 300), chapter: i.dest ? await pageOf(i.dest) : -1, offset: 0, children: depth < 6 ? await read(i.items, depth + 1) : [] })
      }
      return out
    }
    try {
      const toc = await read(await doc.getOutline(), 0)
      if (toc.length) send({ type: 'toc', toc })
    } catch {
      // a book without contents
    }
  }

  async function cover() {
    try {
      const page = await doc.getPage(1)
      const base = page.getViewport({ scale: 1 })
      const viewport = page.getViewport({ scale: Math.min(700 / base.width, 1100 / base.height) })
      const canvas = document.createElement('canvas')
      canvas.width = Math.floor(viewport.width)
      canvas.height = Math.floor(viewport.height)
      await page.render({ canvas, viewport }).promise
      canvas.toBlob(async (b) => {
        if (!b) return
        const data = await b.arrayBuffer()
        send({ type: 'cover', data }, [data])
      }, 'image/jpeg', 0.86)
    } catch {
      // the book keeps the cover drawn for it
    }
  }

  // ---------- its words, and those looked for ----------

  /** The words of a page in one string, and where each piece starts in it. */
  function join(items) {
    let text = ''
    const starts = []
    for (const i of items) {
      if (i.str === undefined) continue
      starts.push(text.length)
      text += i.str
      if (i.hasEOL) text += '\n'
    }
    return { text, starts }
  }

  async function textOf(n) {
    if (!texts.has(n)) texts.set(n, join((await (await doc.getPage(n + 1)).getTextContent()).items).text)
    return texts.get(n)
  }

  const SAME = { œ: 'oe', æ: 'ae', '’': "'", '‘': "'", '“': '"', '”': '"', '\u00ad': '' }
  /** Without accents nor capitals, a word cut at the end of a line made whole; `at`: where each letter was. */
  function fold(s) {
    let out = ''
    const at = []
    for (let i = 0; i < s.length; i++) {
      if ('-\u2010\u00ad'.includes(s[i]) && s[i + 1] === '\n' && /\p{L}/u.test(s[i - 1] || '')) {
        i++
        continue
      }
      let c = /\s/.test(s[i]) ? ' ' : s[i].toLowerCase()
      if (c === ' ' && out.endsWith(' ')) continue
      c = c in SAME ? SAME[c] : c.normalize('NFD').replace(/\p{M}/gu, '')
      for (let k = 0; k < c.length; k++) at.push(i)
      out += c
    }
    at.push(s.length)
    return { out, at }
  }

  let looking = 0
  async function search(id, q) {
    looking = id
    const what = fold(q.trim()).out
    const hits = []
    let letters = false
    const said = (more) => send({ type: 'hits', id, hits, more, noText: !letters && !more })
    if (!what) return said(false)
    for (let n = 0; n < count; n++) {
      let text = ''
      try {
        text = await textOf(n)
      } catch {
        continue
      }
      if (looking !== id) return
      if (/\S/.test(text)) letters = true
      const { out, at } = fold(text)
      for (let i = out.indexOf(what); i >= 0; i = out.indexOf(what, i + what.length)) {
        if (hits.length >= HITS) return said(true)
        const a = at[i]
        const b = at[i + what.length - 1] + 1
        const flat = (x, y) => text.slice(Math.max(0, x), y).replace(/\s+/g, ' ')
        hits.push({ chapter: n, offset: a, length: b - a, before: flat(a - 48, a), match: flat(a, b), after: flat(b, b + 64) })
      }
    }
    said(false)
  }

  function rangesOf(s, h) {
    const out = []
    for (let i = 0; i < s.spans.length; i++) {
      const node = s.spans[i].firstChild
      if (!node || node.nodeType !== 3) continue
      const a = Math.max(0, h.offset - s.starts[i])
      const b = Math.min(node.data.length, h.offset + h.length - s.starts[i])
      if (a >= b) continue
      const r = new Range()
      r.setStart(node, a)
      r.setEnd(node, b)
      out.push(r)
    }
    return out
  }

  /** Colours what was found on the pages shown; `reveal`: brings it on the screen. */
  function paint(reveal) {
    if (!('highlights' in CSS) || typeof Highlight === 'undefined' || !current) return
    const found = []
    const one = []
    const same = (h) => marks.current && h.chapter === marks.current.chapter && h.offset === marks.current.offset
    for (const s of current.sheets) {
      if (!s.spans) continue
      for (const h of marks.found) if (h.chapter === s.n && !same(h)) found.push(...rangesOf(s, h))
      if (marks.current && marks.current.chapter === s.n) one.push(...rangesOf(s, marks.current))
    }
    CSS.highlights.set('pf-found', new Highlight(...found))
    CSS.highlights.set('pf-current', new Highlight(...one))
    if (one.length && (reveal || marks.fresh)) {
      marks.fresh = false
      const r = one[0].getBoundingClientRect()
      const el = current.el
      if (r.top < 40 || r.bottom > innerHeight - 40) el.scrollTop += r.top - innerHeight / 3
      if (r.left < 20 || r.right > innerWidth - 20) el.scrollLeft += r.left - innerWidth / 3
    }
  }

  // ---------- fingers, mouse, keys ----------

  const selecting = () => {
    const s = getSelection()
    return s && !s.isCollapsed
  }
  let hadSelection = false
  addEventListener('pointerdown', (e) => {
    hadSelection = selecting()
    const layer = e.target.closest && e.target.closest('.textLayer')
    if (layer) layer.classList.add('pf-choosing')
  }, { passive: true })
  for (const up of ['pointerup', 'pointercancel']) addEventListener(up, () => document.querySelectorAll('.pf-choosing').forEach((l) => l.classList.remove('pf-choosing')), { passive: true })

  document.addEventListener('click', (e) => {
    if (!current || selecting() || moved || hadSelection) return
    const x = e.clientX / innerWidth
    const side = x < 0.3 ? -1 : x > 0.7 ? 1 : 0
    if (side) step(settings.oneHand ? 1 : side, true)
    else send({ type: 'tap' })
  })

  let from = null
  let moved = false
  let pinch = null
  let dimming = null // a finger going up or down along the left edge
  let beside = null // the leaf that comes with the finger
  const spread = (t) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY)
  const zoomed = (z) => within(Math.round(z * 100) / 100, 0.5, 5)

  addEventListener('touchstart', (e) => {
    if (!current) return
    moved = false
    dimming = null
    if (e.touches.length === 2) {
      release()
      settle()
      from = null
      const t = e.touches
      const x = (t[0].clientX + t[1].clientX) / 2
      const y = (t[0].clientY + t[1].clientY) / 2
      const box = current.pair.getBoundingClientRect()
      pinch = { gap: Math.max(20, spread(t)), by: 1, x, y }
      current.pair.style.transformOrigin = `${x - box.left}px ${y - box.top}px`
      return
    }
    const t = e.touches[0]
    from = e.touches.length === 1 ? { x: t.clientX, y: t.clientY, t: e.timeStamp, wide: current.el.classList.contains('pf-wide'), tall: over(current.el) } : null
  }, { passive: true })

  addEventListener('touchmove', (e) => {
    if (!current) return
    if (pinch) {
      e.preventDefault()
      if (e.touches.length < 2) return
      moved = true
      pinch.by = within(spread(e.touches) / pinch.gap, 0.25, 8)
      current.pair.style.transform = `scale(${pinch.by})`
      return
    }
    if (dimming) {
      e.preventDefault()
      const y = e.touches[0].clientY
      send({ type: 'bright', by: (dimming.y - y) / innerHeight })
      dimming.y = y
      return
    }
    if (!from) return
    if (e.touches.length > 1 || selecting()) return release()
    const dx = e.touches[0].clientX - from.x
    const dy = e.touches[0].clientY - from.y
    if (!moved) {
      if (Math.abs(dx) < 10 && Math.abs(dy) < 12) return
      if (Math.abs(dy) >= Math.abs(dx)) {
        if (!from.tall && !from.wide && from.x < innerWidth * 0.14) {
          e.preventDefault()
          moved = true
          dimming = { y: e.touches[0].clientY }
        }
        from = null
        return
      }
      if (from.wide) return void (from = null) // the page itself moves
      moved = true
      settle()
    }
    e.preventDefault()
    if (calm()) return
    const by = dx < 0 ? 1 : -1
    const to = by > 0 ? next(current.first) : previous(current.first)
    const leaf = to >= 0 && to < count ? leaves.get(to) : null
    if (beside && beside.leaf !== leaf) aside()
    if (leaf && leaf.sheets.length && !beside) {
      beside = { leaf, by }
      leaf.el.classList.add('pf-gone')
      view.append(leaf.el)
      leaf.el.scrollTop = 0
    }
    // Nothing comes after the last page: it holds back.
    const x = to < 0 || to >= count ? dx / 4 : dx
    current.el.style.transform = `translate3d(${x}px, 0, 0)`
    if (beside) beside.leaf.el.style.transform = `translate3d(${x + by * innerWidth}px, 0, 0)`
  }, { passive: false })

  function aside() {
    if (!beside) return
    beside.leaf.el.style.transform = ''
    if (beside.leaf !== current) beside.leaf.el.remove()
    beside = null
  }
  /** The finger lets go without turning: the page comes back. */
  function back(dx) {
    if (!current) return
    current.el.style.transform = ''
    const ease = { duration: 260, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' }
    if (dx && !calm()) {
      current.el.animate([{ transform: `translate3d(${dx}px, 0, 0)` }, { transform: 'none' }], ease)
      if (beside) {
        const { leaf, by } = beside
        beside = null
        leaf.el.style.transform = ''
        const a = leaf.el.animate([{ transform: `translate3d(${dx + by * innerWidth}px, 0, 0)` }, { transform: `translate3d(${by * innerWidth}px, 0, 0)` }], ease)
        a.onfinish = a.oncancel = () => leaf !== current && leaf.el.remove()
      }
    }
    aside()
  }
  function release() {
    if (moved && from) back(0)
    from = null
  }

  addEventListener('touchend', (e) => {
    if (pinch) {
      if (e.touches.length > 1) return
      const { by, x, y } = pinch
      pinch = null
      from = null
      if (!current || Math.abs(by - 1) < 0.04) {
        if (current) current.pair.style.transform = ''
        return
      }
      hold = { x, y }
      zoomTo((current.scale / REAL) * by)
      return
    }
    dimming = null
    if (!from || !moved || !current) return void (from = null)
    const dx = e.changedTouches[0].clientX - from.x
    const fast = Math.abs(dx) / Math.max(1, e.timeStamp - from.t) > 0.35
    from = null
    const by = dx < 0 ? 1 : -1
    const to = by > 0 ? next(current.first) : previous(current.first)
    if ((Math.abs(dx) > innerWidth * 0.22 || (fast && Math.abs(dx) > 24)) && to >= 0) {
      if (to >= count) {
        back(dx / 4)
        step(1)
        return
      }
      beside = null
      wanted = current.first
      step(by, false, calm() ? 0 : dx)
    } else back(to < 0 || to >= count ? dx / 4 : dx)
  })
  addEventListener('touchcancel', () => {
    if (pinch && current) current.pair.style.transform = ''
    pinch = dimming = null
    release()
  })

  /** Smaller than the whole page is the whole page: nothing is gained below. */
  function zoomTo(z) {
    const s = current.sheets
    const whole = Math.min(innerWidth / s.reduce((a, p) => a + p.base.width, 0), innerHeight / Math.max(...s.map((p) => p.base.height))) / REAL
    if (z <= Math.min(whole, 1) * 1.03) {
      send({ type: 'zoom', whole: true })
      if (settings.fit === 'page') relay()
    } else if (zoomed(z) === settings.zoom && settings.fit === 'real') relay()
    else send({ type: 'zoom', zoom: zoomed(z) })
  }

  let wheel = 0
  let pushed = { by: 0, sum: 0, at: 0, since: 0 }
  let pulled = null
  addEventListener('wheel', (e) => {
    if (!current) return
    if (e.ctrlKey) {
      e.preventDefault()
      if (!pulled) {
        pulled = { zoom: current.scale / REAL, timer: 0 }
      }
      pulled.zoom = within(pulled.zoom * Math.exp(-within(e.deltaY, -60, 60) / 260), 0.1, 5)
      hold = { x: e.clientX, y: e.clientY }
      clearTimeout(pulled.timer)
      pulled.timer = setTimeout(() => {
        const z = pulled.zoom
        pulled = null
        zoomTo(z)
      }, 60)
      return
    }
    const now = e.timeStamp
    const el = current.el
    const across = Math.abs(e.deltaX) > Math.abs(e.deltaY)
    const delta = across ? e.deltaX : e.deltaY
    if (across && el.classList.contains('pf-wide')) return
    if (!across && over(el)) {
      const by = Math.sign(delta)
      if (!by || !atEdge(el, by)) return void (pushed = { by: 0, sum: 0, at: now, since: now })
      // Pushed on for a while at the very end, not merely carried there.
      if (pushed.by !== by || now - pushed.at > 700) pushed = { by, sum: 0, at: now, since: now }
      pushed.sum += Math.abs(delta)
      pushed.at = now
      if (pushed.sum > 200 && now - pushed.since > 200) {
        pushed = { by: 0, sum: 0, at: now, since: now }
        step(by, true)
      }
      return
    }
    if (now - wheel < 350 || Math.abs(delta) < 12) return
    wheel = now
    step(delta > 0 ? 1 : -1, !across)
  }, { passive: false })

  addEventListener('keydown', (e) => {
    if (e.altKey || e.metaKey || (e.ctrlKey && e.key.toLowerCase() !== 'f')) return
    if (e.key === 'Tab' || ((e.key === 'Enter' || e.key === ' ') && e.target.closest && e.target.closest('a'))) return
    if (['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', ' ', 'Home', 'End', 'Escape', '+', '-', '='].includes(e.key) || /^[a-z?/]$/i.test(e.key)) {
      e.preventDefault()
      send({ type: 'key', key: e.key, ctrl: e.ctrlKey })
    }
  })

  let resting = 0
  addEventListener('mousemove', () => {
    root.classList.remove('pf-resting')
    clearTimeout(resting)
    resting = setTimeout(() => root.classList.add('pf-resting'), 2500)
  }, { passive: true })

  // ---------- what the interface asks ----------

  const orders = {
    settings: (m) => apply(m.settings),
    open: (m) => void open(m),
    piece: (m) => range && range.onDataRange(m.begin, new Uint8Array(m.data)),
    aid: (m) => {
      const waits = aids.get(m.name) || []
      aids.delete(m.name)
      for (const done of waits) done(m.data)
    },
    password: (m) => unlock && unlock(m.value),
    step: (m) => step(m.by, m.line === true),
    go: (m) => doc && show(m.at),
    zoom: (m) => {
      if (!current) return
      const z = current.scale / REAL
      // To the next quarter, wherever one stands.
      send({ type: 'zoom', zoom: within(m.by > 0 ? (Math.floor(z * 4 + 0.05) + 1) / 4 : (Math.ceil(z * 4 - 0.05) - 1) / 4, 0.5, 5) })
    },
    search: (m) => (doc && m.q ? void search(m.id, m.q) : void (looking = 0)),
    highlight: (m) => {
      marks = { found: m.found, current: m.current, fresh: true }
      paint()
    },
    cover: () => doc && void cover(),
    unselect: () => {
      const s = getSelection()
      if (s) s.removeAllRanges()
    },
    focus: () => current && current.el.focus({ preventScroll: true }),
  }
  addEventListener('message', (e) => {
    if (port || e.source !== parent || !e.ports[0]) return
    port = e.ports[0]
    port.onmessage = (m) => orders[m.data.type] && orders[m.data.type](m.data)
    send({ type: 'ready' })
  })
  parent.postMessage({ type: 'pf-frame' }, '*')
})()
