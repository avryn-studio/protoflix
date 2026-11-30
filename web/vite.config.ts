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
 */
const DEMO_DATA = /[\\/]src[\\/]data[\\/](mock|titles|music|tv|history)\.ts$/

function withoutDemo(): Plugin {
  let outDir = 'dist'
  return {
    name: 'protoflix:without-demo',
    enforce: 'pre',
    configResolved(c) {
      outDir = resolve(c.root, c.build.outDir)
    },
    async resolveId(source, importer, options) {
      if (!importer || /[\\/]data[\\/]none[\\/]/.test(importer)) return null
      const r = await this.resolve(source, importer, { ...options, skipSelf: true })
      const m = r?.id.match(DEMO_DATA)
      return m ? resolve(r!.id, '..', 'none', `${m[1]}.ts`) : null
    },
    closeBundle() {
      rmSync(resolve(outDir, 'media'), { recursive: true, force: true })
    },
  }
}

export default defineConfig(({ command, mode }) => {
  const demo = process.env.VITE_DEMO ? process.env.VITE_DEMO === 'true' : command === 'serve' || mode === 'test'
  return {
    plugins: [react(), ...(demo ? [] : [withoutDemo()])],
    define: { 'import.meta.env.VITE_DEMO': JSON.stringify(String(demo)) },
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
