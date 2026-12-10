import { describe, expect, it } from 'vitest'
import { lineAt } from './lyrics'

describe('lineAt', () => {
  const lines = [{ at_ms: 1000, text: 'a' }, { at_ms: 2500, text: 'b' }, { at_ms: 4000, text: 'c' }]
  it('is the last line whose moment has come', () => {
    expect(lineAt(lines, 0)).toBe(-1)
    expect(lineAt(lines, 1000)).toBe(0)
    expect(lineAt(lines, 3999)).toBe(1)
    expect(lineAt(lines, 90_000)).toBe(2)
  })
})
