import { useMemo } from 'react'
import { jobs, libraries, sessions } from '../../data/mock'
import { useTicker } from '../../lib/motion'

/**
 * Simulated live feed over the mock data, so the management space
 * behaves like it will once wired to the server's event stream (SSE):
 * playing sessions advance, bitrates breathe, running work progresses.
 */

/** Small, deterministic wobble in [-1, 1]. */
function wobble(seed: number, t: number) {
  return Math.sin(t * 0.7 + seed * 1.9) * 0.6 + Math.sin(t * 1.3 + seed) * 0.4
}

export function useLiveSessions() {
  const tick = useTicker(1000)
  return useMemo(() => {
    const t = tick
    return sessions.map((s, i) => {
      const moving = s.state === 'playing'
      return {
        ...s,
        position: moving ? Math.min(s.duration, s.position + t) : s.position,
        bitrateKbps: moving ? Math.round(s.bitrateKbps * (1 + wobble(i, t) * 0.06)) : 0,
      }
    })
  }, [tick])
}

export function useLiveJobs() {
  const tick = useTicker(1000)
  return useMemo(
    () =>
      jobs.map((j) =>
        j.state === 'running' && j.progress !== undefined
          ? { ...j, progress: Math.min(0.99, j.progress + tick * 0.004) }
          : j,
      ),
    [tick],
  )
}

export function useLiveLibraries() {
  const tick = useTicker(1000)
  return useMemo(
    () =>
      libraries.map((l) =>
        l.scan ? { ...l, scan: { ...l.scan, progress: Math.min(0.99, l.scan.progress + tick * 0.003) } } : l,
      ),
    [tick],
  )
}
