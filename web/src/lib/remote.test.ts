import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { answered, drive, driverName, followRemote, foresee, getCasting, heard, isSilent, OPEN_MS, openPicker, otherDriver, playCommand, positionOf, readState, readTarget, sendTo, SILENT_MS, sorted, WAIT_MS } from './remote'
import type { Offer, Target } from './remote'

const api = vi.hoisted(() => vi.fn())
vi.mock('./api', async (real) => ({ ...(await real<typeof import('./api')>()), api }))

const raw = (over: object = {}, state: object = {}) => ({
  device_id: 'dev_tv',
  name: 'Salon',
  account_name: 'Alex',
  same_account: true,
  allowed: true,
  can_launch: true,
  seen_at: '2026-12-13T10:00:00Z',
  state: { screen: 'home', ...state },
  ...over,
})
const tv = (over: object = {}, state: object = {}, now = Date.now()): Target => readTarget(raw(over, state), now)!
const film: Offer = { itemId: 'itm_1', title: 'Film' }

beforeEach(() => {
  vi.useFakeTimers()
  const kept = new Map<string, string>()
  vi.stubGlobal('sessionStorage', { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v), removeItem: (k: string) => void kept.delete(k) })
  followRemote(null)
  followRemote('acc_a')
  api.mockReset().mockResolvedValue({ status: 'sent', id: 'cmd_1' })
})
afterEach(() => {
  followRemote(null)
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('what a TV says of itself', () => {
  it('keeps only known fields, and pictures of this server', () => {
    expect(readState({ screen: 'kitchen', playing: 'yes', position_ms: -4, image: 'https://elsewhere.test/x.jpg' })).toMatchObject({ screen: 'other', playing: false, positionMs: undefined, image: undefined })
    expect(readState({ image: '//elsewhere.test/x.jpg' })?.image).toBeUndefined()
    expect(readState({ image: '/api/v1/images/x' })?.image).toBe('/api/v1/images/x')
    expect(readTarget(null)).toBeUndefined()
  })
  it('says nothing of what a TV plays before its agreement', () => {
    expect(tv({ allowed: false }, { screen: 'player', title: 'Secret' }).state).toBeUndefined()
  })
  it('moves the position on while it plays, and stops for a silent TV', () => {
    const x = tv({}, { screen: 'player', playing: true, position_ms: 10_000, duration_ms: 600_000 }, 0)
    expect(positionOf(x, 5_000)).toBe(15_000)
    expect(positionOf(x, 500_000)).toBe(10_000 + SILENT_MS)
    expect(isSilent(x, SILENT_MS + 1)).toBe(true)
  })
  it('a command drawn ahead does not pass for news of the TV', () => {
    const x = tv({}, { screen: 'player', playing: true, position_ms: 10_000, duration_ms: 600_000 }, 0)
    const y = foresee(x, { type: 'seek', delta_ms: 10_000 }, 4_000)
    expect(positionOf(y, 4_000)).toBe(24_000)
    expect(y.heard).toBe(0)
    expect(foresee(x, { type: 'seek', delta_ms: -60_000 }, 0).state?.positionMs).toBe(0)
  })
})

describe('the list of TVs', () => {
  it('puts those that are off last, without the ghost of one installed again', () => {
    const list = sorted([tv({ device_id: 'ghost', offline: true }), tv({ device_id: 'off', name: 'Chambre', offline: true }), tv(), tv({ device_id: 'lea', account_name: 'Léa', allowed: false })])
    expect(list.map((x) => x.id)).toEqual(['dev_tv', 'lea', 'off'])
  })
})

describe('« Lire sur… »', () => {
  it('sends the place only where the TV cannot know it', () => {
    expect(playCommand(film, { asMe: false, upNext: false })).toMatchObject({ position_ms: undefined, as: undefined })
    expect(playCommand({ ...film, positionMs: 90_000.4 }, { asMe: false, upNext: false })).toMatchObject({ position_ms: 90_000 })
  })
  it('asks for one’s own account only of a TV that can', () => {
    expect(playCommand({ ...film, asMe: true }, { asMe: true, upNext: false })).toMatchObject({ as: 'me' })
    expect(JSON.stringify(playCommand({ ...film, asMe: true }, { asMe: false, upNext: false }))).not.toContain('"as"')
  })
  it('leaves the episode to the account of the TV, unless played as oneself', () => {
    const series = { ...film, parentId: 'itm_s', goOn: true }
    expect(playCommand(series, { asMe: true, upNext: true })).toMatchObject({ up_next: true })
    expect(playCommand({ ...series, asMe: true }, { asMe: true, upNext: true })).toMatchObject({ as: 'me', up_next: undefined })
    expect(JSON.stringify(playCommand(series, { asMe: false, upNext: false }))).not.toContain('up_next')
  })
  it('is done when that TV starts an episode of its own', async () => {
    const other = (state: object) => tv({ same_account: false, up_next: true }, { screen: 'player', ...state })
    await sendTo(other({ item_id: 'itm_7' }), { ...film, goOn: true })
    heard(other({ item_id: 'itm_7' }))
    expect(getCasting().step.at).toBe('opening')
    heard(other({ item_id: 'itm_9' }))
    expect(getCasting()).toMatchObject({ active: 'dev_tv', step: { at: 'idle' } })
  })
  it('a recent TV that does not say it received: said early; received: the film has its time', async () => {
    const recent = tv({}, { passes: true, last_command: 'cmd_0' })
    await sendTo(recent, film)
    vi.advanceTimersByTime(5_000)
    expect(getCasting().step).toMatchObject({ at: 'failed', problem: 'silent' })
    await sendTo(recent, film)
    heard(tv({}, { passes: true, last_command: 'cmd_1' }))
    expect(getCasting().step).toMatchObject({ at: 'opening', received: true })
    vi.advanceTimersByTime(10_000)
    expect(getCasting().step.at).toBe('opening')
  })
  it('is done once the TV shows that title, not another one', async () => {
    openPicker(film)
    await sendTo(tv(), film)
    expect(getCasting().step.at).toBe('opening')
    heard(tv({}, { screen: 'player', item_id: 'itm_2' }))
    expect(getCasting().step.at).toBe('opening')
    heard(tv({}, { screen: 'player', item_id: 'itm_1' }))
    expect(getCasting()).toMatchObject({ active: 'dev_tv', step: { at: 'idle' }, picker: null, started: { itemId: 'itm_1' } })
  })
  it.each([
    ['cannot_launch', 'closed'],
    ['screen_saver', 'asleep'],
    ['cannot_play', 'cannot_play'],
    ['not_found', 'no_start'],
  ])('says why the TV could not: %s', async (error, problem) => {
    await sendTo(tv(), film)
    heard(tv({}, { screen: 'home', error }))
    expect(getCasting().step).toMatchObject({ at: 'failed', problem })
  })
  it('hears the TV when it is quicker than the server’s answer', async () => {
    let reply: (r: object) => void = () => {}
    api.mockReturnValue(new Promise((r) => (reply = r)))
    const sent = sendTo(tv(), film)
    heard(tv({}, { screen: 'home', error: 'cannot_launch' }))
    reply({ status: 'sent', id: 'cmd_1' })
    await sent
    expect(getCasting().step).toMatchObject({ at: 'failed', problem: 'closed' })
  })
  it('does not take the failure of another time for this one', async () => {
    const before = tv({}, { screen: 'home', error: 'cannot_launch' })
    vi.advanceTimersByTime(1_000)
    await sendTo(tv(), film)
    heard(before)
    expect(getCasting().step.at).toBe('opening')
  })
  it('gives up after a while, and forgives a late start', async () => {
    await sendTo(tv(), film)
    vi.advanceTimersByTime(OPEN_MS + 1)
    expect(getCasting().step).toMatchObject({ at: 'failed', problem: 'no_start' })
    heard(tv({}, { screen: 'player', item_id: 'itm_1' }))
    expect(getCasting().step.at).toBe('idle')
  })
  it('waits for the agreement, accepted, refused or without an answer', async () => {
    api.mockResolvedValue({ status: 'pending', id: 'cmd_1', request_id: 'req_1' })
    const other = tv({ allowed: false, same_account: false })
    await sendTo(other, film)
    expect(getCasting().step.at).toBe('waiting')
    answered('dev_tv', true)
    expect(getCasting().step.at).toBe('opening')
    await sendTo(other, film)
    answered('dev_tv', false)
    expect(getCasting().step).toMatchObject({ at: 'failed', problem: 'refused' })
    await sendTo(other, film)
    vi.advanceTimersByTime(WAIT_MS + 1)
    expect(getCasting().step).toMatchObject({ at: 'failed', problem: 'no_answer' })
  })
})

describe('two people on one TV', () => {
  it('names the other one, not this browser', () => {
    const mine = driverName('Alex')
    expect(otherDriver(mine, 'Alex')).toBeUndefined()
    expect(otherDriver('Léa · Pixel 9', 'Alex')).toBe('Léa')
    expect(otherDriver('Alex · Pixel 9', 'Alex')).toBe('Pixel 9')
  })
})

describe('after a reload', () => {
  it('finds the TV again for the same account only', () => {
    drive('dev_tv')
    const kept = sessionStorage.getItem('protoflix.remote')!
    followRemote(null)
    sessionStorage.setItem('protoflix.remote', kept)
    followRemote('acc_a')
    expect(getCasting().active).toBe('dev_tv')
    followRemote('acc_b')
    expect(getCasting().active).toBeNull()
  })
})
