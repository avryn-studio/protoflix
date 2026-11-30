import { t as dict } from '../../i18n'

/*
 * Automatic quality during playback (ADR 0026): the player measures, the
 * server decides. What is measured here goes with each heartbeat: the
 * speed segments arrive at, and how much is held ahead. When the server
 * advises another limit, the player opens a new session at the position
 * reached, under that limit, and says why in a few words.
 */

/** The server's advice, answered to a heartbeat. */
export type Advice = {
  /** 0: no limit, the file may play as it is. */
  max_bitrate_bps: number
  direction: 'down' | 'up'
  reason: 'throughput_low' | 'stalls' | 'throughput_high'
  throughput_bps?: number
}

/**
 * The speed of the link, from the last segments: their bytes over the time
 * they took to arrive, from the first byte. Waiting for the server to
 * produce a segment is not the link's fault and is left out.
 */
export class Throughput {
  private samples: { bytes: number; ms: number }[] = []
  private readonly keep: number
  constructor(keep = 6) {
    this.keep = keep
  }

  sample(bytes: number, ms: number) {
    // Too small or too quick to say anything: a few kilobytes in a millisecond.
    if (bytes < 16_384 || ms <= 0) return
    this.samples.push({ bytes, ms: Math.max(ms, 5) })
    if (this.samples.length > this.keep) this.samples.shift()
  }

  /** Bits per second; undefined until two segments came. */
  estimate(): number | undefined {
    if (this.samples.length < 2) return undefined
    const bytes = this.samples.reduce((n, s) => n + s.bytes, 0)
    const ms = this.samples.reduce((n, s) => n + s.ms, 0)
    return Math.round((bytes * 8 * 1000) / ms)
  }

  reset() {
    this.samples = []
  }
}

/** Milliseconds held ahead of `at` in the range that contains it (0 when none does). */
export function bufferAhead(ranges: { length: number; start(i: number): number; end(i: number): number }, at: number) {
  for (let i = 0; i < ranges.length; i++) {
    if (ranges.start(i) <= at + 0.5 && at <= ranges.end(i) + 0.5) return Math.max(0, Math.round((ranges.end(i) - at) * 1000))
  }
  return 0
}

/** What is buffered before a stream that starts from nothing plays, on a tight link. */
export const START_BUFFER_MS = 4000
/** The most a start waits for it: then it plays with what it has. */
export const START_WAIT_MS = 6000

/**
 * How much a stream that starts from nothing should hold before it plays: START_BUFFER_MS when
 * it takes more than three quarters of the link (the first unevenness of the network would empty
 * a buffer of one segment), none otherwise or when either is unknown. Never more than what is
 * left to play.
 */
export function startBufferMs(streamBps: number | undefined, linkBps: number | null | undefined, leftMs = Infinity): number {
  if (!streamBps || !linkBps || streamBps <= 0.75 * linkBps) return 0
  return Math.max(0, Math.min(START_BUFFER_MS, leftMs - 500))
}

/** What the player says once the change is made: why, and to what. */
export function adaptMessage(a: Advice, height?: number) {
  const ta = dict.player.adaptive
  const to = height ? `${height}p` : ''
  if (a.direction === 'up') return a.max_bitrate_bps === 0 || !to ? ta.upOriginal : ta.up(to)
  const why = a.reason === 'stalls' ? ta.stalls : ta.slow
  return to ? ta.down(why, to) : ta.downPlain(why)
}

/** The quality list with « Automatique » saying what it chose, while it holds a limit. */
export function autoNow<Q extends { id: string; detail: string }>(list: readonly Q[], adapted: { advice: Advice; height?: number } | null): readonly Q[] {
  if (!adapted || adapted.advice.max_bitrate_bps === 0) return list
  const ta = dict.player.adaptive
  const detail = adapted.height ? ta.now(`${adapted.height}p`) : ta.nowReduced
  return list.map((q) => (q.id === 'auto' ? { ...q, detail } : q))
}
