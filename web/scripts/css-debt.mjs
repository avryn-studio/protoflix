// CSS debt ratchet (frontend.md §8): values that belong in tokens.css —
// raw colours, easing curves, pixel font sizes, literal z-indexes — are
// counted per stylesheet. The count may go down, never up, and a new
// stylesheet starts at zero.
//
//   npm run lint:css            check against scripts/css-debt.json
//   npm run lint:css -- --update   record the current counts (after paying debt)
import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

const web = fileURLToPath(new URL('..', import.meta.url))
const baselinePath = join(web, 'scripts', 'css-debt.json')
const exempt = new Set(['src/styles/tokens.css'])

const rules = {
  hex: /#[0-9a-fA-F]{3,8}\b/g,
  easing: /cubic-bezier\(/g,
  fontPx: /font-size:\s*[\d.]+px/g,
  // -2…1 order things inside one component (isolation); layers between
  // components take a name from the --z-* scale.
  zIndex: /z-index:\s*(?:[2-9]|\d{2,})/g,
}

function* sheets(dir) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name)
    if (e.isDirectory()) yield* sheets(p)
    else if (e.name.endsWith('.css')) yield p
  }
}

const current = {}
for (const p of sheets(join(web, 'src'))) {
  const rel = relative(web, p).replaceAll('\\', '/')
  if (exempt.has(rel)) continue
  const text = readFileSync(p, 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
  const counts = {}
  for (const [name, re] of Object.entries(rules)) {
    const n = text.match(re)?.length ?? 0
    if (n) counts[name] = n
  }
  if (Object.keys(counts).length) current[rel] = counts
}

if (process.argv.includes('--update')) {
  const sorted = Object.fromEntries(Object.keys(current).sort().map((k) => [k, current[k]]))
  writeFileSync(baselinePath, JSON.stringify(sorted, null, 2) + '\n')
  console.log(`css-debt: baseline recorded (${Object.keys(sorted).length} stylesheets)`)
  process.exit(0)
}

const baseline = JSON.parse(readFileSync(baselinePath, 'utf8'))
const worse = []
let paid = 0
for (const [file, counts] of Object.entries(current)) {
  for (const [name, n] of Object.entries(counts)) {
    const was = baseline[file]?.[name] ?? 0
    if (n > was) worse.push(`${file}: ${name} ${was} → ${n}`)
  }
}
for (const [file, counts] of Object.entries(baseline)) {
  for (const [name, was] of Object.entries(counts)) paid += Math.max(0, was - (current[file]?.[name] ?? 0))
}

if (worse.length) {
  console.error('css-debt: use the tokens (src/styles/tokens.css) instead of literal values:')
  for (const w of worse) console.error('  ' + w)
  process.exit(1)
}
console.log(`css-debt: ok${paid ? ` (${paid} paid since the baseline: run with --update to record it)` : ''}`)
