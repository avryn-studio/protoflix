import { describe, expect, it, vi } from 'vitest'
import { followAccount, onAccountLeft } from './accountTraces'

function memory(init: Record<string, string> = {}) {
  const m = new Map(Object.entries(init))
  return {
    get length() {
      return m.size
    },
    key: (i: number) => [...m.keys()][i] ?? null,
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
    keys: () => [...m.keys()].sort(),
  }
}

const traces = {
  'protoflix.data.me.history:[]': '{}',
  'protoflix.drops': '{"[\\"lib\\",[\\"Vacances/plage.mp4\\"]]":"dl_1"}',
  'protoflix.ytmusic.got': '{"https://music.youtube.com/watch?v=x":"alb_1"}',
  'protoflix.playback.acc_a': '{}',
  'protoflix.links.extraAddresses': '192.0.2.4',
}
const browser = {
  'protoflix.locale': 'fr',
  'protoflix.hevc.failed': '1',
  'protoflix.tip.second-factor.acc_a': '1',
  'protoflix.accounts.v2': '{}',
}

describe('what an account leaves in a shared browser (audit V1, zone 7)', () => {
  it('keeps it while the same account comes back', () => {
    const s = memory({ ...traces, ...browser, 'protoflix.owner': 'acc_a' })
    expect(followAccount('acc_a', s)).toBe(false)
    expect(s.keys()).toContain('protoflix.drops')
  })

  it('erases it for another account, and keeps the browser’s own settings', () => {
    const s = memory({ ...traces, ...browser, 'protoflix.owner': 'acc_a' })
    expect(followAccount('acc_b', s)).toBe(true)
    expect(s.keys()).toEqual([...Object.keys(browser), 'protoflix.owner'].sort())
    expect(s.getItem('protoflix.owner')).toBe('acc_b')
  })

  it('erases it on signing out, and once for traces from before the rule', () => {
    const out = memory({ ...traces, ...browser, 'protoflix.owner': 'acc_a' })
    expect(followAccount(null, out)).toBe(true)
    expect(out.keys()).toEqual(Object.keys(browser).sort())
    const old = memory({ ...traces })
    expect(followAccount('acc_a', old)).toBe(true)
    expect(old.keys()).toEqual(['protoflix.owner'])
    expect(followAccount('acc_a', old)).toBe(false)
  })

  it('tells the modules that hold some in memory', () => {
    const fn = vi.fn()
    const off = onAccountLeft(fn)
    followAccount('acc_b', memory({ 'protoflix.owner': 'acc_a' }))
    followAccount('acc_b', memory({ 'protoflix.owner': 'acc_b' }))
    off()
    expect(fn).toHaveBeenCalledTimes(1)
  })
})
