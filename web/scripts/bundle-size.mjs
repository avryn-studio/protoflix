// The build's sizes against the budgets (frontend.md §3.10), from dist/.
//
//   node scripts/bundle-size.mjs            the budgets, after `vite build`
//   node scripts/bundle-size.mjs --check    the same, failing when one is over
//   node scripts/bundle-size.mjs --sources  what weighs in the first load, by source
//                                           (needs a build with `--sourcemap`)
//
// First load: index.html's script and every chunk it preloads.
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'

const dist = new URL('../dist/', import.meta.url).pathname.replace(/^\/([A-Z]:)/, '$1')
const assets = join(dist, 'assets')
const kb = (n) => Math.round(n / 102.4) / 10
const gz = (file) => gzipSync(readFileSync(join(dist, file))).length

const BUDGET = {
  /**
   * JS of the first load, gzip. frontend.md aimed at 120 kB; React, React DOM
   * and React Router alone weigh about 95 kB. F8 reached 171 kB; the budget
   * was 175 kB until the module surfaces (ADR 0030) brought the first load
   * to 175.6 kB. Raised to 200 kB by the user's decision (2026-11-08), to
   * leave room for what comes; the size is still watched at each build.
   */
  initial: 200 * 1024,
  /** Any other chunk (a page), gzip; the video library and the shared vendor chunk aside. */
  chunk: 30 * 1024,
}
/**
 * Chunks allowed over the page budget: hls.js (full and light), only loaded by
 * the player and live TV; and, for the administrators only, the management
 * console's text (i18n/<lang>/console.ts, about 38 kB gzip, fetched on
 * entering /admin) and the graph studio (StudioPage, about 60 kB), loaded when
 * it is opened.
 */
const EXEMPT = [/^hls[.-]/, /^console-/, /^StudioPage-/]

const html = readFileSync(join(dist, 'index.html'), 'utf8')
const first = [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.js)"/g)].map((m) => m[1])
const initial = first.reduce((s, f) => s + gz(f), 0)
const chunks = readdirSync(assets)
  .filter((f) => f.endsWith('.js'))
  .map((f) => ({ f, size: gz(join('assets', f)) }))
  .sort((a, b) => b.size - a.size)

const problems = []
if (initial > BUDGET.initial) problems.push(`first load ${kb(initial)} kB gzip > ${kb(BUDGET.initial)} kB`)
for (const c of chunks) {
  if (first.includes(`assets/${c.f}`) || EXEMPT.some((r) => r.test(c.f))) continue
  if (c.size > BUDGET.chunk) problems.push(`${c.f} ${kb(c.size)} kB gzip > ${kb(BUDGET.chunk)} kB`)
}
// The demo's pictures never ship (PRODUCT.md), whatever the build.
if (existsSync(join(dist, 'media')) && !process.env.VITE_DEMO_ALLOWED) problems.push('dist/media/ (demo pictures) is in the build')

console.log(`first load: ${kb(initial)} kB gzip (budget ${kb(BUDGET.initial)}), ${first.length} files`)
for (const f of first) console.log(`  ${String(kb(gz(f))).padStart(6)}  ${f}`)
console.log('largest other chunks:')
for (const c of chunks.filter((c) => !first.includes(`assets/${c.f}`)).slice(0, 6)) console.log(`  ${String(kb(c.size)).padStart(6)}  ${c.f}`)

if (process.argv.includes('--sources')) {
  // Each first-load chunk's minified bytes, shared out to its sources by the source map.
  const by = new Map()
  for (const f of first) {
    const map = join(dist, `${f}.map`)
    if (!existsSync(map)) continue
    const m = JSON.parse(readFileSync(map, 'utf8'))
    const code = readFileSync(join(dist, f), 'utf8').split('\n')
    const B64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'
    let src = 0
    m.mappings.split(';').forEach((line, li) => {
      let col = 0
      const segs = line.split(',').filter(Boolean).map((s) => {
        const v = []
        let shift = 0
        let value = 0
        for (const ch of s) {
          let d = B64.indexOf(ch)
          const cont = d & 32
          d &= 31
          value += d << shift
          if (cont) shift += 5
          else {
            v.push(value & 1 ? -(value >> 1) : value >> 1)
            value = 0
            shift = 0
          }
        }
        return v
      })
      segs.forEach((v, i) => {
        col += v[0]
        if (v.length > 1) src += v[1]
        const end = i + 1 < segs.length ? col + segs[i + 1][0] : code[li]?.length ?? col
        const name = (m.sources[src] ?? '?').replace(/^.*node_modules\//, 'npm:').replace(/^(\.\.\/)+/, '')
        by.set(name, (by.get(name) ?? 0) + Math.max(0, end - col))
      })
    })
  }
  const groups = new Map()
  for (const [name, n] of by) {
    const g = name.startsWith('npm:') ? name.split('/').slice(0, name.startsWith('npm:@') ? 2 : 1).join('/') : name.split('/').slice(0, 3).join('/')
    groups.set(g, (groups.get(g) ?? 0) + n)
  }
  console.log('first load by source (minified, before gzip):')
  for (const [g, n] of [...groups].sort((a, b) => b[1] - a[1]).slice(0, 40)) console.log(`  ${String(kb(n)).padStart(7)}  ${g}`)
}

if (problems.length) {
  console.log(`over budget:\n  ${problems.join('\n  ')}`)
  if (process.argv.includes('--check')) process.exitCode = 1
}
