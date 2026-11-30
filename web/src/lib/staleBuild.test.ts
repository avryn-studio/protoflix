import { describe, expect, it, vi } from 'vitest'
import { isStaleChunk, reloadForUpdate } from './staleBuild'

const memory = () => {
  const m = new Map<string, string>()
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) }
}

describe('a page left open across an update', () => {
  it('knows a part of the site that is gone, in each browser’s words', () => {
    expect(isStaleChunk(new TypeError('Failed to fetch dynamically imported module: https://pf.example/assets/ModuleEntries-tsqSRMMx.js'))).toBe(true)
    expect(isStaleChunk(new TypeError('error loading dynamically imported module: https://pf.example/assets/x.js'))).toBe(true)
    expect(isStaleChunk(new TypeError('Importing a module script failed.'))).toBe(true)
    expect(isStaleChunk(new TypeError('Cannot read properties of undefined (reading "id")'))).toBe(false)
    expect(isStaleChunk(undefined)).toBe(false)
  })

  it('reloads once, and lets the error show if it comes back at once', () => {
    const storage = memory()
    const reload = vi.fn()
    expect(reloadForUpdate(storage, reload, 1_000_000)).toBe(true)
    expect(reloadForUpdate(storage, reload, 1_010_000)).toBe(false)
    expect(reload).toHaveBeenCalledTimes(1)
    // A later update reloads again.
    expect(reloadForUpdate(storage, reload, 1_100_000)).toBe(true)
  })
})
