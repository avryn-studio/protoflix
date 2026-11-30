import { describe, expect, it } from 'vitest'
import { encodeQr, rsDivisor, rsRemainder } from './qr'

// Reads a symbol back the way a scanner does, for level M: format, mask, codewords, blocks, bytes.
function decode(modules: boolean[][]): string {
  const size = modules.length
  const version = (size - 17) / 4
  let format = 0
  for (let i = 0; i <= 5; i++) format |= (modules[i][8] ? 1 : 0) << i
  format |= (modules[7][8] ? 1 : 0) << 6
  format |= (modules[8][8] ? 1 : 0) << 7
  format |= (modules[8][7] ? 1 : 0) << 8
  for (let i = 9; i < 15; i++) format |= (modules[8][14 - i] ? 1 : 0) << i
  format ^= 0x5412
  expect(format >>> 13).toBe(0) // level M
  const mask = (format >>> 10) & 7
  const masks = [
    (x: number, y: number) => (x + y) % 2 === 0,
    (_: number, y: number) => y % 2 === 0,
    (x: number) => x % 3 === 0,
    (x: number, y: number) => (x + y) % 3 === 0,
    (x: number, y: number) => (Math.floor(x / 3) + Math.floor(y / 2)) % 2 === 0,
    (x: number, y: number) => ((x * y) % 2) + ((x * y) % 3) === 0,
    (x: number, y: number) => (((x * y) % 2) + ((x * y) % 3)) % 2 === 0,
    (x: number, y: number) => (((x + y) % 2) + ((x * y) % 3)) % 2 === 0,
  ]
  // Function modules, worked out independently of the encoder's drawing.
  const fixed = (x: number, y: number) => {
    if (x === 6 || y === 6) return true
    if ((x < 9 && y < 9) || (x >= size - 8 && y < 9) || (x < 9 && y >= size - 8)) return true
    if (version >= 7 && ((x >= size - 11 && y < 6) || (y >= size - 11 && x < 6))) return true
    if (version >= 2) {
      const n = Math.floor(version / 7) + 2
      const step = Math.ceil((version * 4 + 4) / (n * 2 - 2)) * 2
      const pos = [6]
      for (let p = size - 7; pos.length < n; p -= step) pos.splice(1, 0, p)
      for (const ay of pos)
        for (const ax of pos) {
          const corner = (ax === 6 && ay === 6) || (ax === 6 && ay === pos[n - 1]) || (ax === pos[n - 1] && ay === 6)
          if (!corner && Math.abs(x - ax) <= 2 && Math.abs(y - ay) <= 2) return true
        }
    }
    return false
  }
  const bits: number[] = []
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5
    for (let vert = 0; vert < size; vert++)
      for (let j = 0; j < 2; j++) {
        const x = right - j
        const y = ((right + 1) & 2) === 0 ? size - 1 - vert : vert
        if (!fixed(x, y)) bits.push(modules[y][x] !== masks[mask](x, y) ? 1 : 0)
      }
  }
  const words: number[] = []
  for (let i = 0; i + 8 <= bits.length; i += 8) words.push(bits.slice(i, i + 8).reduce((a, b) => (a << 1) | b, 0))
  const ecc = [-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26][version]
  const blocks = [-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5][version]
  const short = blocks - (words.length % blocks)
  const shortLen = Math.floor(words.length / blocks)
  const lens = Array.from({ length: blocks }, (_, i) => shortLen - ecc + (i < short ? 0 : 1))
  const per: number[][] = lens.map(() => [])
  let k = 0
  for (let i = 0; i < Math.max(...lens); i++) for (let b = 0; b < blocks; b++) if (i < lens[b]) per[b].push(words[k++])
  const eccs: number[][] = lens.map(() => [])
  for (let i = 0; i < ecc; i++) for (let b = 0; b < blocks; b++) eccs[b].push(words[k++])
  per.forEach((d, b) => expect(rsRemainder(d, rsDivisor(ecc))).toEqual(eccs[b]))
  const data = per.flat()
  const stream = data.flatMap((w) => Array.from({ length: 8 }, (_, i) => (w >>> (7 - i)) & 1))
  const read = (from: number, n: number) => stream.slice(from, from + n).reduce((a, b) => (a << 1) | b, 0)
  expect(read(0, 4)).toBe(0b0100)
  const cc = version < 10 ? 8 : 16
  const len = read(4, cc)
  const bytes = Array.from({ length: len }, (_, i) => read(4 + cc + i * 8, 8))
  return new TextDecoder().decode(new Uint8Array(bytes))
}

describe('qr', () => {
  it('computes Reed-Solomon codewords as the standard’s worked example', () => {
    // "HELLO WORLD", version 1-M (thonky.com's QR tutorial).
    const data = [32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17]
    expect(rsRemainder(data, rsDivisor(10))).toEqual([196, 35, 39, 119, 235, 215, 231, 226, 93, 23])
  })

  it('reads back what it wrote, at every size a sign-in link takes', () => {
    for (const n of [1, 14, 30, 60, 100, 150, 213]) {
      const text = 'protoflix://signin?server=http://é'.slice(0, Math.min(n, 34)).padEnd(n - 1, 'x')
      const qr = encodeQr(text)
      expect(qr.size).toBeLessThanOrEqual(57)
      expect(decode(qr.modules)).toBe(text)
    }
  })

  it('refuses what does not fit', () => {
    expect(() => encodeQr('x'.repeat(214))).toThrow()
  })
})
