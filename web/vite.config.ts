import { createReadStream, mkdirSync, readdirSync, readFileSync, realpathSync, renameSync, rmSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'
import type { Plugin } from 'vite'

/*
 * The demo (frontend.md §3.4, decision D6): synthetic catalogue, accounts and
 * figures, with TMDB pictures in public/media. It is the development server's
 * mode when no ProtoFlix server answers, and never ships: a production build
 * swaps data/*.ts for the empty data/none/*.ts and leaves public/media out.
 * VITE_DEMO=true builds a demo anyway (a showcase); VITE_DEMO=false runs the
 * development server without it.
 * VITE_DEMO=open builds the public demo of protoflix.club/essayer/ (site/, lot
 * 9): data/open/*.ts, the Blender Foundation's open movies, in place of the
 * demo data, their frames in public/open and no TMDB picture; served under
 * /essayer/, with no request leaving for a server (lib/openDemo.ts).
 */
const DEMO_DATA = /[\\/]src[\\/]data[\\/](mock|titles|music|tv|history)\.ts$/

/** Swaps the demo data for data/<set>/*.ts and leaves out the public folders the build must not carry. */
function demoData(set: 'none' | 'open', drop: string[]): Plugin {
  let outDir = 'dist'
  return {
    name: `protoflix:demo-${set}`,
    enforce: 'pre',
    configResolved(c) {
      outDir = resolve(c.root, c.build.outDir)
    },
    async resolveId(source, importer, options) {
      if (!importer || /[\\/]data[\\/](none|open)[\\/]/.test(importer)) return null
      const r = await this.resolve(source, importer, { ...options, skipSelf: true })
      const m = r?.id.match(DEMO_DATA)
      return m ? resolve(r!.id, '..', set, `${m[1]}.ts`) : null
    },
    closeBundle() {
      for (const d of drop) rmSync(resolve(outDir, d), { recursive: true, force: true })
    },
  }
}

/*
 * The source maps of a production build (ADR 0053): made without the comment
 * that points a browser to them ("hidden"), then moved out of dist/ into
 * dist-maps/, so no server ever serves them. The release keeps them apart
 * (deploy/package/build.sh) and scripts/unmap.mjs reads an error's stack
 * with them.
 */
function mapsApart(): Plugin {
  let outDir = 'dist'
  let maps = 'dist-maps'
  return {
    name: 'protoflix:maps-apart',
    apply: 'build',
    configResolved(c) {
      outDir = resolve(c.root, c.build.outDir)
      maps = resolve(c.root, 'dist-maps')
    },
    closeBundle() {
      rmSync(maps, { recursive: true, force: true })
      const walk = (d: string) => {
        for (const e of readdirSync(d, { withFileTypes: true })) {
          const p = join(d, e.name)
          if (e.isDirectory()) walk(p)
          else if (e.name.endsWith('.map')) {
            const to = join(maps, relative(outDir, p))
            mkdirSync(dirname(to), { recursive: true })
            renameSync(p, to)
          }
        }
      }
      walk(outDir)
    },
  }
}

/*
 * PDF.js runs in the closed page of the book reader, from the file as it was published
 * (features/books/pdfjs.ts). A build copies it untouched; the development server would
 * rewrite it as one of the site's modules, which that page cannot load.
 */
function pdfAsIs(): Plugin {
  const at = resolve(import.meta.dirname, 'node_modules/pdfjs-dist')
  return {
    name: 'protoflix:pdf-as-is',
    // Its licences, and those of the fonts and decoders that go with it, are shipped too.
    generateBundle() {
      const kept = ['LICENSE', 'cmaps/LICENSE', 'standard_fonts/LICENSE_FOXIT', 'standard_fonts/LICENSE_LIBERATION', 'wasm/LICENSE_JBIG2', 'wasm/LICENSE_PDFJS_JBIG2', 'wasm/LICENSE_OPENJPEG', 'wasm/LICENSE_PDFJS_OPENJPEG']
      this.emitFile({ type: 'asset', fileName: 'licences/pdfjs.txt', source: kept.map((f) => `==== pdfjs-dist/${f} ====\n\n${readFileSync(join(at, f), 'utf8')}`).join('\n\n') })
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const file = req.url?.match(/^\/node_modules\/pdfjs-dist\/legacy\/build\/(pdf(?:\.worker)?\.min\.mjs)\?no-inline$/)?.[1]
        if (!file) return next()
        res.setHeader('Content-Type', 'text/javascript')
        createReadStream(join(at, 'legacy/build', file)).on('error', next).pipe(res)
      })
    },
  }
}

/** In French, a space before « : ; ! ? % » » and after « « » keeps its sign: a line never starts with a lone mark. */
export const keepSigns = (s: string) => s.replace(/ (?=[»:;!?%](?![\p{L}\p{N}]))|(?<=«) /gu, '\u00a0')

/*
 * The French texts are written with ordinary spaces, easy to type and to search
 * for; the browser receives unbreakable ones where typography asks for them.
 * Only inside strings, one character for one: source maps stay true. The unit
 * tests read the texts as written.
 */
function frenchSpaces(): Plugin {
  return {
    name: 'protoflix:french-spaces',
    enforce: 'post',
    transform(code, id) {
      if (!/[\\/]src[\\/]i18n[\\/]fr[\\/]\w+\.ts$/.test(id)) return null
      let out = code
      const walk = (n: unknown): void => {
        if (Array.isArray(n)) return n.forEach(walk)
        if (!n || typeof n !== 'object') return
        const { type, start, end, value } = n as { type?: string; start: number; end: number; value?: unknown }
        if ((type === 'Literal' && typeof value === 'string') || type === 'TemplateElement') {
          out = out.slice(0, start) + keepSigns(out.slice(start, end)) + out.slice(end)
        } else Object.values(n).forEach(walk)
      }
      walk(this.parse(code).body)
      return { code: out, map: null }
    },
  }
}

export default defineConfig(({ command, mode }) => {
  const open = process.env.VITE_DEMO === 'open'
  const demo = open || (process.env.VITE_DEMO ? process.env.VITE_DEMO === 'true' : command === 'serve' || mode === 'test')
  return {
    base: open ? '/essayer/' : '/',
    plugins: [react(), pdfAsIs(), ...(mode === 'test' ? [] : [frenchSpaces()]), ...(open ? [demoData('open', ['media', 'medias'])] : demo ? [] : [demoData('none', ['media', 'open', 'medias']), mapsApart()])],
    // A production build makes its source maps, kept out of dist/ (mapsApart).
    build: { sourcemap: open || demo ? false : 'hidden' },
    define: { 'import.meta.env.VITE_DEMO': JSON.stringify(String(demo)), 'import.meta.env.VITE_DEMO_OPEN': JSON.stringify(String(open)) },
    // In development the API comes from the Go server (server/, port 8096): same
    // origin for the browser, so session cookies and CSRF work as in production.
    // PROTOFLIX_API_TARGET points the proxy elsewhere (the end-to-end tests' own server).
    server: {
      // A second work copy may borrow the first one's packages (a link): their fonts are served too.
      fs: { allow: ['..', realpathSync(resolve(import.meta.dirname, 'node_modules'))] },
      proxy: { '/api': { target: process.env.PROTOFLIX_API_TARGET ?? 'http://127.0.0.1:8096', ws: false } },
    },
    // Unit tests read every dictionary, the console's included (fetched with /admin in the app).
    test: { setupFiles: ['./src/test-setup.ts'] },
  }
})
