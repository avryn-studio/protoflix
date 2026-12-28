import library from 'pdfjs-dist/legacy/build/pdf.min.mjs?url&no-inline'
import worker from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url&no-inline'

/*
 * PDF.js (Mozilla, Apache-2.0), as files to hand to the closed page that runs it (ADR
 * 0073): this side never executes it. Fetched when a PDF opens, never before. The build
 * for browsers a few years old: a tenth heavier, and it opens on more phones.
 */
export const pdfLibrary = { library, worker }

/** What only some PDFs need: letters of Asia, the plain fonts a file does not carry, two kinds of pictures. Its JavaScript engine is left out. */
const aids = import.meta.glob<string>(
  [
    '/node_modules/pdfjs-dist/cmaps/*.bcmap', // i18n-ignore: files
    '/node_modules/pdfjs-dist/standard_fonts/*.{pfb,ttf}', // i18n-ignore: files
    '/node_modules/pdfjs-dist/wasm/{jbig2,openjpeg}.wasm', // i18n-ignore: files
  ],
  { query: '?url&no-inline', import: 'default', eager: true },
)
const byName = new Map(Object.entries(aids).map(([path, url]) => [path.slice(path.lastIndexOf('/') + 1), url]))

/** The address of one of them, by its name: a name we did not ship has none. */
export const pdfAid = (name: string) => byName.get(name)
