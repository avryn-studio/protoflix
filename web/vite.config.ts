import { rmSync } from 'node:fs'
import { resolve } from 'node:path'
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

export default defineConfig(({ command, mode }) => {
  const open = process.env.VITE_DEMO === 'open'
  const demo = open || (process.env.VITE_DEMO ? process.env.VITE_DEMO === 'true' : command === 'serve' || mode === 'test')
  return {
    base: open ? '/essayer/' : '/',
    plugins: [react(), ...(open ? [demoData('open', ['media', 'medias'])] : demo ? [] : [demoData('none', ['media', 'open', 'medias'])])],
    define: { 'import.meta.env.VITE_DEMO': JSON.stringify(String(demo)), 'import.meta.env.VITE_DEMO_OPEN': JSON.stringify(String(open)) },
    // In development the API comes from the Go server (server/, port 8096): same
    // origin for the browser, so session cookies and CSRF work as in production.
    // PROTOFLIX_API_TARGET points the proxy elsewhere (the end-to-end tests' own server).
    server: {
      proxy: { '/api': { target: process.env.PROTOFLIX_API_TARGET ?? 'http://127.0.0.1:8096', ws: false } },
    },
    // Unit tests read every dictionary, the console's included (fetched with /admin in the app).
    test: { setupFiles: ['./src/test-setup.ts'] },
  }
})
