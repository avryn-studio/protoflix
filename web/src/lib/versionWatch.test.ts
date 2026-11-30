import { afterEach, describe, expect, it, vi } from 'vitest'
import type { StreamState } from '../api/store'
import { resetVersionWatch, startVersionWatch } from './versionWatch'

function setup(versions: string[]) {
  let emit: (s: StreamState) => void = () => {}
  const read = vi.fn(() => Promise.resolve(versions.shift() ?? 'unknown'))
  const reload = vi.fn()
  startVersionWatch({
    read,
    reload,
    subscribe: (fn) => {
      emit = fn
      return () => {}
    },
  })
  const flush = () => new Promise((r) => setTimeout(r, 0))
  return { read, reload, flush, emit: (s: StreamState) => emit(s) }
}

describe('the version watch', () => {
  afterEach(() => resetVersionWatch())

  it('takes the first version as the reference, and reloads when the server comes back in another', async () => {
    const w = setup(['1.2.0', '1.3.0'])
    w.emit('reconnecting')
    w.emit('connected')
    await w.flush()
    expect(w.reload).not.toHaveBeenCalled()
    // The server restarts: the stream drops, then comes back.
    w.emit('reconnecting')
    w.emit('connected')
    await w.flush()
    expect(w.read).toHaveBeenCalledTimes(2)
    expect(w.reload).toHaveBeenCalledOnce()
  })

  it('leaves the page alone when the server comes back in the same version', async () => {
    const w = setup(['1.2.0', '1.2.0'])
    w.emit('connected')
    await w.flush()
    w.emit('down')
    w.emit('connected')
    await w.flush()
    expect(w.read).toHaveBeenCalledTimes(2)
    expect(w.reload).not.toHaveBeenCalled()
  })

  it('reads nothing while the stream stays connected', async () => {
    const w = setup(['1.2.0'])
    w.emit('connected')
    w.emit('connected')
    await w.flush()
    expect(w.read).toHaveBeenCalledOnce()
  })

  it('takes no failed read for a version', async () => {
    const w = setup([])
    w.read.mockImplementationOnce(() => Promise.reject(new Error('down')))
    w.read.mockImplementationOnce(() => Promise.resolve('1.2.0'))
    w.read.mockImplementationOnce(() => Promise.resolve('1.2.0'))
    for (let n = 0; n < 3; n++) {
      w.emit('reconnecting')
      w.emit('connected')
      await w.flush()
    }
    expect(w.read).toHaveBeenCalledTimes(3)
    expect(w.reload).not.toHaveBeenCalled()
  })
})
