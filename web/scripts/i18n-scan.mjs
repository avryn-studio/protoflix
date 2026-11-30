// Lists the interface text written in the code instead of the dictionaries (i18n/).
// node scripts/i18n-scan.mjs [--summary] [--check]
//
// Text a person reads belongs in src/i18n/{fr,en}/ (frontend.md §3.8). Not
// counted: data/ (the demo's catalogue, content rather than interface, left
// out of the real build in F8), tests, and any line marked `i18n-ignore`
// (on it or just above): codes, technical names, endonyms.
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { parseAst } from 'rolldown/parseAst'

const root = new URL('../src/', import.meta.url).pathname.replace(/^\/([A-Z]:)/, '$1')
const files = []
const walk = (d) => {
  for (const n of readdirSync(d)) {
    const p = join(d, n)
    if (statSync(p).isDirectory()) walk(p)
    else if (/\.tsx?$/.test(n) && !/\.test\.tsx?$|\.d\.ts$/.test(n)) files.push(p)
  }
}
walk(root)

/** Looks like words a person reads: a letter run with a space, or an accented letter. */
const human = (s) => /[A-Za-zÀ-ÿ]{2,}/.test(s) && (/[À-ÿ’«»…]/.test(s) || /[A-Za-z]{2,}[ ,.:!?'][ A-Za-zÀ-ÿ]/.test(s))
/** Attributes and properties that always hold text a person reads, even one word. */
const TEXT_KEYS = new Set(['label', 'title', 'placeholder', 'aria-label', 'alt', 'hint', 'empty', 'description', 'text', 'message', 'note', 'detail', 'summary', 'heading', 'caption', 'tooltip', 'lead', 'subtitle', 'action', 'cta', 'what', 'help'])
const SKIP_KEYS = new Set(['className', 'href', 'to', 'path', 'key', 'id', 'type', 'name', 'method', 'role', 'd', 'viewBox', 'src', 'rel', 'target', 'fill', 'stroke'])

const found = []
for (const f of files) {
  const rel = relative(root, f).replaceAll('\\', '/')
  if (rel.startsWith('i18n/') || rel.startsWith('data/')) continue
  const code = readFileSync(f, 'utf8')
  let ast
  try {
    ast = parseAst(code, { lang: f.endsWith('x') ? 'tsx' : 'ts' })
  } catch (e) {
    console.error(rel, e.message)
    continue
  }
  const lines = code.split('\n')
  const ignored = (n) => /i18n-ignore/.test(lines[n - 1] ?? '') || /i18n-ignore/.test(lines[n - 2] ?? '')
  const words = (s) => /[A-Za-zÀ-ÿ]{2,}/.test(s)
  const line = (pos) => code.slice(0, pos).split('\n').length
  const visit = (n, parent, key) => {
    if (!n || typeof n !== 'object') return
    if (Array.isArray(n)) return n.forEach((x) => visit(x, parent, key))
    if (n.type === 'ImportDeclaration' || n.type === 'ExportAllDeclaration' || n.type === 'TSLiteralType' || n.type === 'TSTypeAnnotation') return
    if (n.type === 'CallExpression' && n.callee?.name === 't') return
    if (n.type === 'JSXAttribute' && SKIP_KEYS.has(n.name?.name)) return
    if (n.type === 'Property' && !n.computed && SKIP_KEYS.has(n.key?.name ?? n.key?.value)) return visit(n.key, n, 'key')
    let text = null
    let any = false
    if (n.type === 'Literal' && typeof n.value === 'string' && key !== 'key') {
      text = n.value
      const owner = parent?.type === 'JSXAttribute' ? parent.name?.name : parent?.type === 'Property' && key === 'value' ? (parent.key?.name ?? parent.key?.value) : null
      any = TEXT_KEYS.has(owner)
    } else if (n.type === 'JSXText') {
      text = n.value.trim()
      any = true
    } else if (n.type === 'TemplateElement') text = n.value.cooked
    if (text && (any ? words(text) : human(text)) && !ignored(line(n.start))) found.push({ file: rel, line: line(n.start), text: text.replace(/\s+/g, ' ').slice(0, 90) })
    for (const k of Object.keys(n)) if (k !== 'type' && k !== 'start' && k !== 'end') visit(n[k], n, k)
  }
  visit(ast.body, null, 'body')
}

if (process.argv.includes('--summary')) {
  const by = {}
  for (const x of found) by[x.file] = (by[x.file] ?? 0) + 1
  for (const [f, n] of Object.entries(by).sort((a, b) => b[1] - a[1])) console.log(String(n).padStart(4), f)
  console.log(found.length, 'strings in', Object.keys(by).length, 'files')
} else for (const x of found) console.log(`${x.file}:${x.line}  ${x.text}`)
process.exitCode = found.length && process.argv.includes('--check') ? 1 : 0
