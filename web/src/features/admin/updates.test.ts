import { describe, expect, it } from 'vitest'
import { ApiError } from '../../lib/api'
import { updateAttention } from './overview'
import { clickError, failedBefore, isMajor, nextStep, notesOf, phaseOf, windowOf } from './updates'
import type { Install, UpdateStatus } from './updates'

const status = (o: Partial<UpdateStatus> = {}): UpdateStatus => ({
  current_version: '1.2.0',
  managed: true,
  enabled: true,
  policy: 'notify',
  state: 'idle',
  latest: null,
  progress: 0,
  last_check: '2026-11-07T08:00:00Z',
  last_result: null,
  feature: { id: 'system.updates', name: 'Mises à jour', description: '', state: 'enabled', state_detail: null, capabilities: {}, settings: [] },
  ...o,
})
const release = { version: '1.3.0', released_at: '2026-11-06T10:00:00Z', size_bytes: 42_000_000 }
const failure = { from: '1.2.0', to: '1.3.0', ok: false, rolled_back: true, finished_at: '2026-11-07T03:10:00Z' }

describe('the update phases', () => {
  it('says first what this installation cannot do, then what the admin chose', () => {
    expect(phaseOf(status({ managed: false, latest: release }))).toBe('unmanaged')
    expect(phaseOf(status({ enabled: false, latest: release }))).toBe('off')
    // It could, but cannot verify a release: said before « off ».
    expect(phaseOf(status({ enabled: false, feature: { id: 'system.updates', name: '', description: '', state: 'unavailable', state_detail: 'no key', capabilities: {}, settings: [] } }))).toBe('unavailable')
    expect(phaseOf(status())).toBe('current')
    expect(phaseOf(status({ latest: release, state: 'available' }))).toBe('available')
    expect(phaseOf(status({ latest: release, state: 'downloading' }))).toBe('downloading')
    expect(phaseOf(status({ latest: release, state: 'waiting_for_playback' }))).toBe('waiting')
    expect(phaseOf(status({ latest: release, state: 'applying' }))).toBe('applying')
  })

  it('knows a major version, whatever its spelling', () => {
    expect(isMajor('1.9.4', '2.0.0')).toBe(true)
    expect(isMajor('v1.2.0', '1.3.0')).toBe(false)
    expect(isMajor('dev', '1.3.0')).toBe(false)
  })

  it('remembers a release that already failed here', () => {
    expect(failedBefore(status({ latest: release, last_result: failure }))).toBe(true)
    expect(failedBefore(status({ latest: { ...release, version: '1.3.1' }, last_result: failure }))).toBe(false)
  })

  it('reads the installation hours from the module, with the server defaults', () => {
    expect(windowOf(undefined)).toEqual({ start: 3, end: 6 })
    const m = { settings: [{ key: 'window_start', value: 1 }, { key: 'window_end', default: 5 }] } as never
    expect(windowOf(m)).toEqual({ start: 1, end: 5 })
  })

  it('turns release notes into paragraphs and lists, as text', () => {
    expect(notesOf('## Nouveautés\n- Les mises à jour\n* Ma bibliothèque\n\nCorrections <b>diverses</b>\nsur deux lignes')).toEqual([
      { kind: 'p', text: 'Nouveautés' },
      { kind: 'ul', items: ['Les mises à jour', 'Ma bibliothèque'] },
      { kind: 'p', text: 'Corrections <b>diverses</b> sur deux lignes' },
    ])
    expect(notesOf(undefined)).toEqual([])
  })

  it('says a refused click in the screen words', () => {
    const words = { source: 'source', noArtifact: 'artifact', needsSocket: 'socket', busy: 'busy', off: 'off', space: 'space', failed: 'failed' }
    expect(clickError(new ApiError(502, 'update_source_failed', 'x'), words)).toBe('source')
    expect(clickError(new ApiError(409, 'update_needs_socket', 'x'), words)).toBe('socket')
    expect(clickError(new ApiError(507, 'update_no_space', 'x'), words)).toBe('space')
    expect(clickError(new ApiError(500, 'internal', 'x'), words)).toBe('failed')
    expect(clickError(new Error('x'), words)).toBe('failed')
  })
})

describe('following an installation', () => {
  const start: Install = { step: 'asked', from: '1.2.0', to: '1.3.0', since: 0 }
  const answers = (v: string) => () => Promise.resolve(v)
  const gone = () => Promise.reject(new Error('refused'))
  const says = (s: UpdateStatus) => () => Promise.resolve(s)

  it('goes down, then done when the server answers in the new version', async () => {
    const down = await nextStep(start, gone, says(status()))
    expect(down.step).toBe('down')
    expect((await nextStep(down, gone, says(status()))).step).toBe('down')
    expect((await nextStep(down, answers('1.3.0'), says(status()))).step).toBe('done')
  })

  it('waits while the old server still answers and still installs', async () => {
    expect(await nextStep(start, answers('1.2.0'), says(status({ latest: release, state: 'applying' })))).toBe(start)
  })

  it('says the way back when the old version returns with a failed result', async () => {
    const down: Install = { ...start, step: 'down' }
    const back = status({ latest: release, state: 'available', last_result: { ...failure, error: 'no answer in 5m' } })
    expect(await nextStep(down, answers('1.2.0'), says(back))).toMatchObject({ step: 'rolled_back', error: 'no answer in 5m' })
  })

  it('does not take an older failure of the same release for this one', async () => {
    const i: Install = { ...start, before: failure.finished_at }
    const s = status({ latest: release, state: 'applying', last_result: failure })
    expect((await nextStep(i, answers('1.2.0'), says(s))).step).toBe('asked')
  })

  it('says when the installer never took the request', async () => {
    const s = status({ latest: release, state: 'available', last_error: 'the installer did not answer' })
    expect(await nextStep(start, answers('1.2.0'), says(s))).toMatchObject({ step: 'stuck', error: 'the installer did not answer' })
  })

  it('keeps looking while the server answers but not yet its admin API', async () => {
    const down: Install = { ...start, step: 'down' }
    expect(await nextStep(down, answers('1.2.0'), () => Promise.reject(new Error('503')))).toBe(down)
  })
})

describe('the overview', () => {
  const now = Date.parse('2026-11-07T12:00:00Z')

  it('raises a release to install', () => {
    expect(updateAttention(status({ latest: release, state: 'available' }), now)).toMatchObject([{ id: 'update', tone: 'info' }])
  })

  it('raises a recent way back rather than the same release again', () => {
    expect(updateAttention(status({ latest: release, state: 'available', last_result: failure }), now).map((a) => a.id)).toEqual(['update-failed'])
    expect(updateAttention(status({ last_result: { ...failure, finished_at: '2026-10-01T03:10:00Z' } }), now)).toEqual([])
  })

  it('says nothing while the module is off', () => {
    expect(updateAttention(status({ enabled: false, latest: release }), now)).toEqual([])
  })
})
