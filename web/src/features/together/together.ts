import type { components } from '../../api/schema'
import { resource } from '../../api/store'
import { api } from '../../lib/api'
import { playerPath } from '../../lib/routes'

/*
 * Synced playback (ADR 0064): the room's state comes from the server; each
 * player sets itself on the expected position. Here: the clock, the sums,
 * the calls, and the room this tab is in.
 */

export type Room = components['schemas']['TogetherRoom']
export type Reply = components['schemas']['TogetherReply']
export type Media = { item_id: string; title_id: string; season?: number; episode?: number }

/** Beyond this, the player jumps to the expected position. */
export const SEEK_MS = 1500
/** Under SEEK_MS and beyond this, the player plays a little faster or slower until it catches up. */
export const NUDGE_MS = 300
/** A catch-up under way goes on until the gap is this small, so the rate does not flip at NUDGE_MS. */
export const SETTLED_MS = 100
/** Waiting for data this long counts as waiting: shorter waits are nobody's business. */
export const WAIT_COUNTS_MS = 1000
export const BEAT_MS = 3000
/** A jump goes to the room once the person stops jumping for this long. */
export const SEEK_SETTLE_MS = 300

/* ---------- The clock ---------- */

/**
 * The server's clock, from the calls' round trips: the offset of the shortest
 * of the last few, a short trip saying the most about the instant the server answered.
 */
export class Clock {
  private samples: { rtt: number; offset: number }[] = []
  offset = 0
  sample(sentAt: number, receivedAt: number, serverMs: number) {
    const rtt = Math.max(0, receivedAt - sentAt)
    this.samples = [...this.samples.slice(-7), { rtt, offset: serverMs - (sentAt + receivedAt) / 2 }]
    this.offset = this.samples.reduce((a, b) => (b.rtt < a.rtt ? b : a)).offset
  }
  now(local = Date.now()) {
    return local + this.offset
  }
}

export const clock = new Clock()

/* ---------- The sums ---------- */

/** Where the room is at serverNow, in ms. A resume announced ahead holds the position until it comes. */
export function expectedMs(r: Pick<Room, 'playing' | 'position_ms' | 'at_ms'>, serverNow: number): number {
  return r.playing && serverNow > r.at_ms ? r.position_ms + (serverNow - r.at_ms) : r.position_ms
}

/** Whether the room plays now (and not only from an instant still to come). */
export const runsNow = (r: Pick<Room, 'playing' | 'at_ms'>, serverNow: number) => r.playing && serverNow >= r.at_ms

/**
 * What to do about a gap (local minus expected, ms): jump, or play at a rate
 * that closes it. `catching` says a catch-up is under way (the rate is off 1).
 */
export function correction(driftMs: number, catching = false): { seek: boolean; rate: number } {
  const a = Math.abs(driftMs)
  if (a > SEEK_MS) return { seek: true, rate: 1 }
  if (a > (catching ? SETTLED_MS : NUDGE_MS)) return { seek: false, rate: driftMs > 0 ? 0.95 : 1.05 }
  return { seek: false, rate: 1 }
}

/** The player's address for what plays in the room, at a position (seconds). */
export function roomPath(m: Room['media'], seconds: number): string {
  const path = playerPath(m.title_id, m.season || undefined, m.episode || undefined)
  return `${path}${path.includes('?') ? '&' : '?'}t=${Math.max(0, Math.floor(seconds))}`
}

/** Two replies of the same room: the newer one. */
export function newer(a: Reply | null | undefined, b: Reply | null | undefined): Reply | null {
  if (!a) return b ?? null
  if (!b || b.room.id !== a.room.id) return a
  return b.room.version > a.room.version ? b : a
}

/* ---------- The calls ---------- */

async function call(path: string, init: { method?: string; body?: unknown } = {}): Promise<Reply> {
  const sent = Date.now()
  const r = await api<Reply>(path, init)
  clock.sample(sent, Date.now(), r.server_time_ms)
  return r
}

const base = '/api/v1/together'
const room = (id: string) => `${base}/rooms/${encodeURIComponent(id)}`

export const open = (m: Media, positionMs: number, playing: boolean) =>
  call(`${base}/rooms`, { method: 'POST', body: { ...m, position_ms: Math.round(positionMs), playing } })
export const join = (code: string) => call(`${base}/join`, { method: 'POST', body: { code } })
export const get = (id: string) => call(room(id))
export const act = (id: string, a: { type: 'play' | 'pause' | 'seek' | 'item'; position_ms?: number } & Partial<Media>) =>
  call(`${room(id)}/actions`, { method: 'POST', body: { ...a, position_ms: a.position_ms === undefined ? undefined : Math.round(a.position_ms) } })
export const beat = (id: string, positionMs: number, buffering: boolean) =>
  call(`${room(id)}/heartbeat`, { method: 'POST', body: { position_ms: Math.max(0, Math.round(positionMs)), buffering } })
export const quit = (id: string) => api<void>(`${room(id)}/members/me`, { method: 'DELETE' })

/** The room as the event stream keeps it (together.state goes to each member device). */
export const roomResource = resource<[string], Reply>({
  name: 'together.room',
  fetch: ([id]) => get(id),
  events: {
    'together.state': (current, payload) => {
      const p = payload as Reply
      return p?.room && current && p.room.id === current.room.id && p.room.version > current.room.version ? p : current
    },
  },
})

/* ---------- The room this tab is in ---------- */

const KEY = 'protoflix.together' // i18n-ignore: storage key
type Held = { room: string; item: string }
let held: Held | null = (() => {
  try {
    return JSON.parse(sessionStorage.getItem(KEY) ?? 'null') as Held | null
  } catch {
    return null
  }
})()
const listeners = new Set<() => void>()

export const current = () => held
export function hold(h: Held | null) {
  held = h
  try {
    if (h) sessionStorage.setItem(KEY, JSON.stringify(h))
    else sessionStorage.removeItem(KEY)
  } catch {
    /* private browsing: the room lasts as long as the page */
  }
  for (const fn of [...listeners]) fn()
}
export function onHeld(fn: () => void) {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

/*
 * The player page holds the room: when it closes and none opens again within
 * half a second (the next episode, or React mounting twice in development),
 * the tab leaves the room.
 */
let players = 0
let closing: number | undefined
export function playerOpened() {
  players++
  window.clearTimeout(closing)
}
export function playerClosed() {
  players = Math.max(0, players - 1)
  window.clearTimeout(closing)
  closing = window.setTimeout(() => {
    if (players === 0) leave()
  }, 500)
}

/** Leaves the room for good (the player page closes, or « Quitter »). */
export function leave() {
  const h = held
  hold(null)
  if (h) void quit(h.room).catch(() => undefined)
}
