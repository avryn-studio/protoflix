// Reads the stack of a web error with the build's source maps (ADR 0053).
//
//   node scripts/unmap.mjs <maps> [stack.txt]
//
// <maps> is dist-maps/ of the build, or the release's
// protoflix-<version>-web-sourcemaps.tar.gz unpacked. The stack comes from
// the file, or from the standard input: what Gestion › Serveur › Erreurs
// récentes shows of an app.web error. Each place "assets/<name>.js:<line>:<col>"
// is followed by the place in the sources, and the function's name when the
// map has it. No dependency: the maps' mappings are decoded here.
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

const B64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'
const DIGIT = new Map([...B64].map((c, i) => [c, i]))

/** Decodes one segment's Base64 VLQ values. */
export function vlq(s) {
  const out = []
  let n = 0
  let shift = 0
  for (const c of s) {
    const d = DIGIT.get(c)
    if (d === undefined) throw new Error(`unmap: not a VLQ digit: ${c}`)
    n += (d & 31) << shift
    if (d & 32) {
      shift += 5
      continue
    }
    out.push(n & 1 ? -(n >>> 1) : n >>> 1)
    n = 0
    shift = 0
  }
  return out
}

/** The decoded lines of a map: per generated line, its segments [col, source, line, col, name?], sorted. */
export function decode(map) {
  const lines = []
  let source = 0
  let line = 0
  let col = 0
  let name = 0
  for (const text of map.mappings.split(';')) {
    const segs = []
    let gen = 0
    for (const s of text.split(',')) {
      if (!s) continue
      const v = vlq(s)
      gen += v[0]
      if (v.length < 4) {
        segs.push([gen])
        continue
      }
      source += v[1]
      line += v[2]
      col += v[3]
      const seg = [gen, source, line, col]
      if (v.length > 4) {
        name += v[4]
        seg.push(name)
      }
      segs.push(seg)
    }
    lines.push(segs)
  }
  return lines
}

/** The place in the sources of a 1-based line and column of the built script, or null. */
export function lookup(map, lines, line, column) {
  const segs = lines[line - 1]
  if (!segs) return null
  // The last segment at or before the column (segments are sorted).
  let lo = 0
  let hi = segs.length - 1
  let best = null
  while (lo <= hi) {
    const mid = (lo + hi) >> 1
    if (segs[mid][0] <= column - 1) {
      best = segs[mid]
      lo = mid + 1
    } else hi = mid - 1
  }
  if (!best || best.length < 4) return null
  const src = (map.sourceRoot ?? '') + map.sources[best[1]]
  return { source: src.replace(/^(\.\.\/)+/, ''), line: best[2] + 1, column: best[3] + 1, name: best.length > 4 ? map.names[best[4]] : undefined }
}

const PLACE = /(assets\/[A-Za-z0-9._-]{1,100}\.js):(\d{1,7}):(\d{1,7})/g

/** The stack, each place of a built script followed by its place in the sources. */
export function unmap(stack, mapsDir) {
  const cache = new Map()
  const mapOf = (file) => {
    if (!cache.has(file)) {
      const p = join(mapsDir, `${file}.map`)
      if (!existsSync(p)) cache.set(file, null)
      else {
        const map = JSON.parse(readFileSync(p, 'utf8'))
        cache.set(file, { map, lines: decode(map) })
      }
    }
    return cache.get(file)
  }
  return stack.replace(PLACE, (all, file, line, col) => {
    const m = mapOf(file)
    if (!m) return `${all} [no map]`
    const at = lookup(m.map, m.lines, Number(line), Number(col))
    if (!at) return `${all} [not mapped]`
    return `${all} → ${at.source}:${at.line}:${at.column}${at.name ? ` (${at.name})` : ''}`
  })
}

if (/(^|[\\/])unmap\.mjs$/.test(process.argv[1] ?? '')) {
  const [dir, file] = process.argv.slice(2)
  if (!dir) {
    console.error('usage: node scripts/unmap.mjs <maps folder> [stack file]')
    process.exit(2)
  }
  const stack = readFileSync(file ?? 0, 'utf8')
  process.stdout.write(unmap(stack, dir))
}
