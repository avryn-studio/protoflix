import { api, ApiError } from './api'

/*
 * A stream that broke off (a cut, a session ended while paused): what the
 * server says of its session decides what the player does, video and music
 * alike. As the apps do (Playback.kt, afterNetworkFailure).
 */

export type Asked<S> =
  /** Still open: its stream can be read again. */
  | { is: 'live'; session: S }
  /** Ended (a long pause, a server restarted): another one is opened at the same place. */
  | { is: 'ended' }
  /** An administrator stopped it: never opened again by itself. */
  | { is: 'stopped' }
  /** The server does not answer. */
  | { is: 'away' }

/** The server's code for a session an administrator stopped. */
export const STOPPED = 'session_stopped' // i18n-ignore: server code

/** What an error says of the session it is about. */
function refusal(e: unknown): Exclude<Asked<never>, { is: 'live' }> {
  if (!(e instanceof ApiError) || e.status === 0 || e.status === 429 || e.status >= 500) return { is: 'away' }
  return { is: e.code === STOPPED ? 'stopped' : 'ended' }
}

/** The waits before each question to a server that does not answer: a little over a minute in all. */
const WAITS_MS = [0, 2_000, 5_000, 10_000, 20_000, 30_000]

/**
 * Asks what became of a session, again for a while when the server does not
 * answer; null once `wanted` says nobody waits for the answer any more.
 */
export async function askSession<S extends { delivery: { url?: string } }>(id: string, wanted: () => boolean): Promise<Asked<S> | null> {
  let said: Asked<S> = { is: 'away' }
  for (const ms of WAITS_MS) {
    if (ms) await new Promise((r) => setTimeout(r, ms))
    if (!wanted()) return null
    // An ended session is still described, without an address for its stream.
    said = await api<S>(`/api/v1/playback/sessions/${id}`).then((session): Asked<S> => (session.delivery.url ? { is: 'live', session } : { is: 'ended' }), refusal)
    if (!wanted()) return null
    if (said.is !== 'away') break
  }
  return said
}

/** Says yes at most `max` times within `windowMs`: a stream that keeps failing is not opened again forever. */
export function fewTimes(max = 3, windowMs = 120_000): () => boolean {
  let times: number[] = []
  return () => {
    const now = Date.now()
    times = times.filter((t) => now - t < windowMs)
    if (times.length >= max) return false
    times.push(now)
    return true
  }
}
