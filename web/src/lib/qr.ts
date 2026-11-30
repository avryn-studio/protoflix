/*
 * A QR code encoder, small enough to keep rather than a dependency: byte mode, error correction level M
 * (15 % of the code may be lost), versions 1 to 10, up to 213 bytes. Enough for a link of a server
 * address and a token (the phone's sign-in, PhoneSignIn). Follows ISO/IEC 18004 as Project Nayuki's
 * reference encoder lays it out (MIT): the same tables and steps, for this one case.
 */

// Level M, versions 0 (unused) to 10: error correction codewords per block, and blocks.
const ECC_PER_BLOCK = [-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26]
const BLOCKS = [-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5]
const MAX_VERSION = 10
const FORMAT_M = 0 // level M's two bits in the format information

/** A square of modules, true for dark, row by row: modules[y][x]. */
export type QrCode = { size: number; modules: boolean[][] }

/** Encodes text as UTF-8 bytes. Throws past 213 bytes. */
export function encodeQr(text: string): QrCode {
  const data = new TextEncoder().encode(text)
  let version = 1
  for (; version <= MAX_VERSION; version++) {
    const countBits = version < 10 ? 8 : 16
    if (4 + countBits + data.length * 8 <= dataCodewords(version) * 8) break
  }
  if (version > MAX_VERSION) throw new Error('qr: text too long') // i18n-ignore: a programming error

  // Mode, length, the bytes; then the end, padding to a byte, and the pad bytes.
  const capacity = dataCodewords(version) * 8
  const bits: number[] = []
  const put = (value: number, n: number) => {
    for (let i = n - 1; i >= 0; i--) bits.push((value >>> i) & 1)
  }
  put(0b0100, 4)
  put(data.length, version < 10 ? 8 : 16)
  for (const b of data) put(b, 8)
  put(0, Math.min(4, capacity - bits.length))
  put(0, (8 - (bits.length % 8)) % 8)
  for (let pad = 0xec; bits.length < capacity; pad ^= 0xec ^ 0x11) put(pad, 8)
  const codewords: number[] = []
  for (let i = 0; i < bits.length; i += 8) codewords.push(bits.slice(i, i + 8).reduce((a, b) => (a << 1) | b, 0))

  const qr = new Grid(version)
  qr.drawFunctionPatterns()
  qr.drawCodewords(withErrorCorrection(version, codewords))
  let best = 0
  let bestPenalty = Infinity
  for (let mask = 0; mask < 8; mask++) {
    qr.applyMask(mask)
    qr.drawFormat(mask)
    const p = qr.penalty()
    if (p < bestPenalty) {
      best = mask
      bestPenalty = p
    }
    qr.applyMask(mask) // XOR again: undone
  }
  qr.applyMask(best)
  qr.drawFormat(best)
  return { size: qr.size, modules: qr.modules }
}

/** The modules of the symbol that carry data and error correction, in bits. */
function rawDataModules(ver: number): number {
  let n = (16 * ver + 128) * ver + 64
  if (ver >= 2) {
    const align = Math.floor(ver / 7) + 2
    n -= (25 * align - 10) * align - 55
    if (ver >= 7) n -= 36
  }
  return n
}

function dataCodewords(ver: number): number {
  return Math.floor(rawDataModules(ver) / 8) - ECC_PER_BLOCK[ver] * BLOCKS[ver]
}

/** Splits the data in blocks, adds each its Reed-Solomon codewords, and interleaves them. */
function withErrorCorrection(ver: number, data: number[]): number[] {
  const blocks = BLOCKS[ver]
  const eccLen = ECC_PER_BLOCK[ver]
  const raw = Math.floor(rawDataModules(ver) / 8)
  const shortBlocks = blocks - (raw % blocks)
  const shortLen = Math.floor(raw / blocks)
  const divisor = rsDivisor(eccLen)
  const all: number[][] = []
  for (let i = 0, k = 0; i < blocks; i++) {
    const dat = data.slice(k, k + shortLen - eccLen + (i < shortBlocks ? 0 : 1))
    k += dat.length
    const ecc = rsRemainder(dat, divisor)
    if (i < shortBlocks) dat.push(0) // a place kept so every block is as long; skipped below
    all.push(dat.concat(ecc))
  }
  const out: number[] = []
  for (let i = 0; i < all[0].length; i++) {
    all.forEach((block, j) => {
      if (i !== shortLen - eccLen || j >= shortBlocks) out.push(block[i])
    })
  }
  return out
}

/** Product in GF(2^8) modulo x^8 + x^4 + x^3 + x^2 + 1. */
function gfMul(x: number, y: number): number {
  let z = 0
  for (let i = 7; i >= 0; i--) {
    z = (z << 1) ^ ((z >>> 7) * 0x11d)
    z ^= ((y >>> i) & 1) * x
  }
  return z
}

export function rsDivisor(degree: number): number[] {
  const result = new Array<number>(degree).fill(0)
  result[degree - 1] = 1
  let root = 1
  for (let i = 0; i < degree; i++) {
    for (let j = 0; j < degree; j++) {
      result[j] = gfMul(result[j], root)
      if (j + 1 < degree) result[j] ^= result[j + 1]
    }
    root = gfMul(root, 0x02)
  }
  return result
}

export function rsRemainder(data: number[], divisor: number[]): number[] {
  const result = new Array<number>(divisor.length).fill(0)
  for (const b of data) {
    const factor = b ^ (result.shift() as number)
    result.push(0)
    divisor.forEach((coef, i) => (result[i] ^= gfMul(coef, factor)))
  }
  return result
}

const MASKS: ((x: number, y: number) => boolean)[] = [
  (x, y) => (x + y) % 2 === 0,
  (_, y) => y % 2 === 0,
  (x) => x % 3 === 0,
  (x, y) => (x + y) % 3 === 0,
  (x, y) => (Math.floor(x / 3) + Math.floor(y / 2)) % 2 === 0,
  (x, y) => ((x * y) % 2) + ((x * y) % 3) === 0,
  (x, y) => (((x * y) % 2) + ((x * y) % 3)) % 2 === 0,
  (x, y) => (((x + y) % 2) + ((x * y) % 3)) % 2 === 0,
]

class Grid {
  readonly version: number
  readonly size: number
  readonly modules: boolean[][]
  private readonly fixed: boolean[][]

  constructor(version: number) {
    this.version = version
    this.size = version * 4 + 17
    this.modules = Array.from({ length: this.size }, () => new Array<boolean>(this.size).fill(false))
    this.fixed = Array.from({ length: this.size }, () => new Array<boolean>(this.size).fill(false))
  }

  private set(x: number, y: number, dark: boolean) {
    this.modules[y][x] = dark
    this.fixed[y][x] = true
  }

  drawFunctionPatterns() {
    const s = this.size
    for (let i = 0; i < s; i++) {
      this.set(6, i, i % 2 === 0)
      this.set(i, 6, i % 2 === 0)
    }
    this.finder(3, 3)
    this.finder(s - 4, 3)
    this.finder(3, s - 4)
    const pos = this.alignmentPositions()
    const last = pos.length - 1
    pos.forEach((y, i) =>
      pos.forEach((x, j) => {
        if (!((i === 0 && j === 0) || (i === 0 && j === last) || (i === last && j === 0))) this.alignment(x, y)
      }),
    )
    this.drawFormat(0) // reserves its modules; drawn again with the chosen mask
    this.drawVersion()
  }

  private finder(cx: number, cy: number) {
    for (let dy = -4; dy <= 4; dy++) {
      for (let dx = -4; dx <= 4; dx++) {
        const x = cx + dx
        const y = cy + dy
        const d = Math.max(Math.abs(dx), Math.abs(dy))
        if (x >= 0 && x < this.size && y >= 0 && y < this.size) this.set(x, y, d !== 2 && d !== 4)
      }
    }
  }

  private alignment(cx: number, cy: number) {
    for (let dy = -2; dy <= 2; dy++) {
      for (let dx = -2; dx <= 2; dx++) this.set(cx + dx, cy + dy, Math.max(Math.abs(dx), Math.abs(dy)) !== 1)
    }
  }

  private alignmentPositions(): number[] {
    if (this.version === 1) return []
    const n = Math.floor(this.version / 7) + 2
    const step = Math.ceil((this.version * 4 + 4) / (n * 2 - 2)) * 2
    const out = [6]
    for (let p = this.size - 7; out.length < n; p -= step) out.splice(1, 0, p)
    return out
  }

  drawFormat(mask: number) {
    const data = (FORMAT_M << 3) | mask
    let rem = data
    for (let i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537)
    const bits = ((data << 10) | rem) ^ 0x5412
    const bit = (i: number) => ((bits >>> i) & 1) !== 0
    const s = this.size
    for (let i = 0; i <= 5; i++) this.set(8, i, bit(i))
    this.set(8, 7, bit(6))
    this.set(8, 8, bit(7))
    this.set(7, 8, bit(8))
    for (let i = 9; i < 15; i++) this.set(14 - i, 8, bit(i))
    for (let i = 0; i < 8; i++) this.set(s - 1 - i, 8, bit(i))
    for (let i = 8; i < 15; i++) this.set(8, s - 15 + i, bit(i))
    this.set(8, s - 8, true) // the dark module
  }

  private drawVersion() {
    if (this.version < 7) return
    let rem = this.version
    for (let i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >>> 11) * 0x1f25)
    const bits = (this.version << 12) | rem
    for (let i = 0; i < 18; i++) {
      const dark = ((bits >>> i) & 1) !== 0
      const a = this.size - 11 + (i % 3)
      const b = Math.floor(i / 3)
      this.set(a, b, dark)
      this.set(b, a, dark)
    }
  }

  /** In two-module columns from the bottom right, up then down, around the function patterns. */
  drawCodewords(data: number[]) {
    const s = this.size
    let i = 0
    for (let right = s - 1; right >= 1; right -= 2) {
      if (right === 6) right = 5 // the vertical timing pattern
      for (let vert = 0; vert < s; vert++) {
        for (let j = 0; j < 2; j++) {
          const x = right - j
          const upward = ((right + 1) & 2) === 0
          const y = upward ? s - 1 - vert : vert
          if (!this.fixed[y][x] && i < data.length * 8) {
            this.modules[y][x] = ((data[i >>> 3] >>> (7 - (i & 7))) & 1) !== 0
            i++
          }
        }
      }
    }
  }

  applyMask(mask: number) {
    const m = MASKS[mask]
    for (let y = 0; y < this.size; y++) {
      for (let x = 0; x < this.size; x++) if (!this.fixed[y][x] && m(x, y)) this.modules[y][x] = !this.modules[y][x]
    }
  }

  /** The standard's score of what makes a symbol hard to read: long runs, blocks, finder look-alikes, imbalance. */
  penalty(): number {
    const s = this.size
    const at = (x: number, y: number, rows: boolean) => (rows ? this.modules[y][x] : this.modules[x][y])
    let p = 0
    for (const rows of [true, false]) {
      for (let y = 0; y < s; y++) {
        let run = 0
        let prev = false
        let window = 0
        for (let x = 0; x < s; x++) {
          const c = at(x, y, rows)
          if (x > 0 && c === prev) {
            run++
          } else {
            if (run >= 5) p += run - 2
            run = 1
          }
          prev = c
          window = ((window << 1) | (c ? 1 : 0)) & 0x7ff
          // 1:1:3:1:1 with four light modules on a side, the light margin outside counting as light.
          if (x >= 10 && (window === 0b10111010000 || window === 0b00001011101)) p += 40
        }
        if (run >= 5) p += run - 2
      }
    }
    let dark = 0
    for (let y = 0; y < s; y++) {
      for (let x = 0; x < s; x++) {
        const c = this.modules[y][x]
        if (c) dark++
        if (x < s - 1 && y < s - 1 && c === this.modules[y][x + 1] && c === this.modules[y + 1][x] && c === this.modules[y + 1][x + 1]) p += 3
      }
    }
    const total = s * s
    p += (Math.ceil(Math.abs(dark * 20 - total * 10) / total) - 1) * 10
    return p
  }
}

/** The dark modules as one SVG path, in module units, behind a quiet zone of [margin] modules. */
export function qrPath(qr: QrCode, margin = 4): string {
  let d = ''
  qr.modules.forEach((row, y) =>
    row.forEach((dark, x) => {
      if (dark) d += `M${x + margin} ${y + margin}h1v1h-1z`
    }),
  )
  return d
}
