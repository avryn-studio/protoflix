import { mkdirSync, utimesSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { crc32, deflateSync } from 'node:zlib'

/*
 * The books of the scenarios, made here: an EPUB of several chapters that also carries
 * what a hostile one would (scripts, distant pictures, a page that calls the server), a
 * PDF with its outline, and a protected EPUB. Nothing is kept in the repository.
 */

function zip(entries: [name: string, data: Buffer][]) {
  const parts: Buffer[] = []
  const central: Buffer[] = []
  let at = 0
  for (const [name, data] of entries) {
    const n = Buffer.from(name)
    const head = Buffer.alloc(30)
    head.writeUInt32LE(0x04034b50, 0)
    head.writeUInt16LE(20, 4)
    head.writeUInt16LE(0x0800, 6)
    head.writeUInt32LE(crc32(data), 14)
    head.writeUInt32LE(data.length, 18)
    head.writeUInt32LE(data.length, 22)
    head.writeUInt16LE(n.length, 26)
    const dir = Buffer.alloc(46)
    dir.writeUInt32LE(0x02014b50, 0)
    dir.writeUInt16LE(20, 4)
    head.copy(dir, 6, 4, 30)
    dir.writeUInt32LE(at, 42)
    parts.push(head, n, data)
    central.push(dir, n)
    at += head.length + n.length + data.length
  }
  const dir = Buffer.concat(central)
  const end = Buffer.alloc(22)
  end.writeUInt32LE(0x06054b50, 0)
  end.writeUInt16LE(entries.length, 8)
  end.writeUInt16LE(entries.length, 10)
  end.writeUInt32LE(dir.length, 12)
  end.writeUInt32LE(at, 16)
  return Buffer.concat([...parts, dir, end])
}

/** A cover: dusk over the sea and the beam of a lighthouse. */
function cover(w = 400, h = 600) {
  const rows = Buffer.alloc((w * 3 + 1) * h)
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      const sky = y / h
      const beam = Math.abs(y - 190 - (x - 250) * -0.22) < 6 + Math.abs(x - 250) * 0.16 && x < 250
      const tower = y > 180 && y < 470 && Math.abs(x - 262) < 13 + (y - 180) * 0.05
      const lamp = y > 160 && y <= 180 && Math.abs(x - 262) < 16
      const sea = y > 455 + 6 * Math.sin(x / 22)
      const rgb = lamp ? [255, 224, 150] : tower ? [236, 226, 212] : sea ? [24, 46 + ((x + y) % 9), 72] : beam ? [240, 178, 110] : [60 + 150 * sky, 48 + 70 * sky, 96 + 8 * sky]
      rows.set(rgb.map(Math.round), y * (w * 3 + 1) + 1 + x * 3)
    }
  }
  const chunk = (type: string, data: Buffer) => {
    const body = Buffer.concat([Buffer.from(type), data])
    const out = Buffer.alloc(body.length + 8)
    out.writeUInt32BE(data.length, 0)
    body.copy(out, 4)
    out.writeUInt32BE(crc32(body), body.length + 4)
    return out
  }
  const head = Buffer.alloc(13)
  head.writeUInt32BE(w, 0)
  head.writeUInt32BE(h, 4)
  head.set([8, 2, 0, 0, 0], 8)
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', head), chunk('IDAT', deflateSync(rows)), chunk('IEND', Buffer.alloc(0))])
}

type Epub = { title: string; author: string; series?: [string, number]; description?: string; publisher?: string; date?: string; cover?: Buffer; chapters: [title: string, body: string][]; more?: [string, Buffer][] }

const page = (title: string, body: string) => `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>${title}</title><link rel="stylesheet" href="style.css"/></head><body>${body}</body></html>`

function epub(b: Epub) {
  const items = b.chapters.map((_, i) => `<item id="c${i}" href="c${i}.xhtml" media-type="application/xhtml+xml"/>`).join('')
  const opf = `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="u"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="u">essai</dc:identifier><dc:title>${b.title}</dc:title><dc:language>fr</dc:language><dc:creator>${b.author}</dc:creator>${b.description ? `<dc:description>${b.description}</dc:description>` : ''}${b.publisher ? `<dc:publisher>${b.publisher}</dc:publisher>` : ''}${b.date ? `<dc:date>${b.date}</dc:date>` : ''}${b.series ? `<meta name="calibre:series" content="${b.series[0]}"/><meta name="calibre:series_index" content="${b.series[1]}"/>` : ''}</metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="css" href="style.css" media-type="text/css"/>${b.cover ? '<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>' : ''}${items}</manifest><spine>${b.chapters.map((_, i) => `<itemref idref="c${i}"/>`).join('')}</spine></package>`
  const text = (s: string) => Buffer.from(s)
  return zip([
    ['mimetype', text('application/epub+zip')],
    ['META-INF/container.xml', text('<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>')],
    ['OEBPS/book.opf', text(opf)],
    ['OEBPS/nav.xhtml', text(page('Table', `<nav epub:type="toc"><ol>${b.chapters.map(([t], i) => `<li><a href="c${i}.xhtml">${t}</a></li>`).join('')}</ol></nav>`))],
    ['OEBPS/style.css', text('h1{font-weight:normal;text-align:center;margin:3em 0 2em}p{margin:0;text-indent:1.4em;text-align:justify;background:url(https://distant.invalid/css.png)}')],
    ...(b.cover ? [['OEBPS/cover.png', b.cover] as [string, Buffer]] : []),
    ...b.chapters.map(([t, body], i): [string, Buffer] => [`OEBPS/c${i}.xhtml`, text(page(t, body))]),
    ...(b.more ?? []),
  ])
}

const pdfText = (s: string) => s.replace(/[\\()]/g, '\\$&')

function pdf(title: string, author: string, pages: [string, string[]][]) {
  const objects: string[] = []
  const n = pages.length
  const pageId = (i: number) => 5 + i * 2
  const outline = 5 + n * 2
  objects.push(`<< /Type /Catalog /Pages 2 0 R /Outlines ${outline} 0 R /OpenAction << /S /JavaScript /JS (app.alert\\(1\\)) >> >>`)
  objects.push(`<< /Type /Pages /Count ${n} /Kids [${pages.map((_, i) => `${pageId(i)} 0 R`).join(' ')}] >>`)
  objects.push('<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding /WinAnsiEncoding >>')
  objects.push(`<< /Title (${pdfText(title)}) /Author (${pdfText(author)}) >>`)
  pages.forEach(([head, lines], i) => {
    const body = `0.16 0.24 0.34 rg 0 780 595 62 re f 1 g BT /F1 24 Tf 60 802 Td (${pdfText(head)}) Tj ET 0 g BT /F1 13 Tf 60 730 Td 20 TL ${lines.map((l) => `(${pdfText(l)}) Tj T*`).join(' ')} ET`
    objects.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] ${i === 0 && n > 2 ? `/Annots [<< /Type /Annot /Subtype /Link /Border [0 0 0] /Rect [55 660 260 690] /Dest [${pageId(2)} 0 R /XYZ 0 842 0] >> << /Type /Annot /Subtype /Link /Border [0 0 0] /Rect [55 640 260 658] /A << /S /URI /URI (https://example.org/phares) >> >>] ` : ''}/Resources << /Font << /F1 3 0 R >> >> /Contents ${pageId(i) + 1} 0 R >>`)
    objects.push(`<< /Length ${Buffer.byteLength(body, 'latin1')} >>\nstream\n${body}\nendstream`)
  })
  objects.push(`<< /Type /Outlines /First ${outline + 1} 0 R /Last ${outline + n} 0 R /Count ${n} >>`)
  pages.forEach(([head], i) => objects.push(`<< /Title (${pdfText(head)}) /Parent ${outline} 0 R /Dest [${pageId(i)} 0 R /XYZ 0 842 0] ${i > 0 ? `/Prev ${outline + i} 0 R` : ''} ${i < n - 1 ? `/Next ${outline + i + 2} 0 R` : ''} >>`))
  let out = '%PDF-1.4\n'
  const at = objects.map((o, i) => {
    const pos = Buffer.byteLength(out, 'latin1')
    out += `${i + 1} 0 obj\n${o}\nendobj\n`
    return pos
  })
  const xref = Buffer.byteLength(out, 'latin1')
  out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${at.map((p) => `${String(p).padStart(10, '0')} 00000 n \n`).join('')}trailer << /Size ${objects.length + 1} /Root 1 0 R /Info 4 0 R >>\nstartxref\n${xref}\n%%EOF`
  return Buffer.from(out, 'latin1')
}

/** Sentences of our own, turned round for each paragraph: long enough for many pages. */
const sentences = [
  'Le phare s’allumait à la même heure depuis cent ans, et personne au village ne levait plus la tête.',
  'Ce soir-là pourtant, la lumière tourna dans l’autre sens.',
  'Anselme posa sa lampe sur la table et compta les marches, une par une, comme on compte les jours.',
  'La mer montait sans bruit entre les rochers, avec cette patience des choses qui savent qu’elles arriveront.',
  'Il y avait dans le registre une page que personne n’avait signée.',
  '« Vous n’êtes pas le premier à poser la question », dit la gardienne en refermant la porte.',
  'Le vent sentait le varech et la peinture fraîche.',
  'Plus loin, une barque rentrait, si lente qu’on l’aurait crue peinte sur l’eau.',
]
const paragraphs = (n: number, from: number) => Array.from({ length: n }, (_, i) => `<p id="p${i}">${Array.from({ length: 4 }, (_, k) => sentences[(from + i * 3 + k * 5) % sentences.length]).join(' ')}</p>`).join('')

/** What a hostile chapter tries; each attempt that ran would show in the page or on the network. */
const hostile = `<script>parent.document.title='piege';fetch('/api/v1/me')</script><img src="https://distant.invalid/a.png" alt="image distante" onerror="document.body.innerHTML='piege'"/><svg xmlns="http://www.w3.org/2000/svg" onload="document.body.innerHTML='piege'"/><iframe src="/api/v1/me"></iframe>`

/** Writes the books. */
export function makeBooks(dir: string) {
  const write = (name: string, data: Buffer) => {
    mkdirSync(dirname(join(dir, name)), { recursive: true })
    writeFileSync(join(dir, name), data)
    // A file just written is left alone by the scan until it settles.
    const old = new Date(Date.now() - 3_600_000)
    utimesSync(join(dir, name), old, old)
  }
  write(
    'Lenoir/Le Phare à l’envers.epub',
    epub({
      title: 'Le Phare à l’envers',
      author: 'Jeanne Lenoir',
      series: ['Les Gardiens', 1],
      publisher: 'Éditions d’Essai',
      date: '2024-03-12',
      description: 'Au bout de la presqu’île, un phare se met à tourner dans l’autre sens. Anselme, venu réparer une horloge, découvre un registre où manque une signature.',
      cover: cover(),
      chapters: [
        ['Le registre', `<h1>Le registre</h1>${hostile}${paragraphs(22, 0)}<p>Voir <a href="c2.xhtml#p3">la troisième nuit</a> ou <a href="https://example.org/phares">un site</a>.</p>`],
        ['Cent marches', `<h1>Cent marches</h1>${paragraphs(26, 3)}`],
        ['La troisième nuit', `<h1>La troisième nuit</h1>${paragraphs(20, 5)}<p>Le mot introuvable était scintillement.</p>`],
      ],
    }),
  )
  write('Lenoir/La Gardienne.epub', epub({ title: 'La Gardienne', author: 'Jeanne Lenoir', series: ['Les Gardiens', 2], cover: cover(), chapters: [['Un', `<h1>Un</h1>${paragraphs(8, 1)}`], ['Deux', `<h1>Deux</h1><p>La lampe<a href="#n1" epub:type="noteref"><sup>1</sup></a> brûlait encore. Personne ne parlait.</p><p><img src="cover.png" alt="Le phare au soir"/></p>${paragraphs(3, 2)}<aside id="n1" epub:type="footnote"><p>Une lampe à huile, réglée chaque soir.</p></aside>`]] }))
  write(
    'Marin/Carnet de bord.pdf',
    pdf('Carnet de bord', 'Paul Marin', [
      ['Premier jour', ['Vent de nord-ouest, mer belle.', 'Nous quittons le port avant l\'aube.', '', 'Voir le troisieme jour.', 'Un site sur les phares.']],
      ['Deuxieme jour', ['Brume jusqu\'a midi.', 'Un cachalot au large, a deux milles.']],
      ['Troisieme jour', ['Terre en vue.', 'La lumiere du phare nous gui-', 'dait. Fin du voyage.']],
    ]),
  )
  write(
    'Protégé/Livre verrouillé.epub',
    epub({
      title: 'Livre verrouillé',
      author: 'Une Autrice',
      chapters: [['Un', '<p>illisible</p>']],
      more: [
        ['META-INF/rights.xml', Buffer.from('<rights/>')],
        ['META-INF/encryption.xml', Buffer.from('<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><EncryptedData xmlns="http://www.w3.org/2001/04/xmlenc#"><EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><CipherData><CipherReference URI="OEBPS/c0.xhtml"/></CipherData></EncryptedData></encryption>')],
      ],
    }),
  )
}
