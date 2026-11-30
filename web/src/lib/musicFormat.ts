import type { Album } from '../data/music'

/* Track and album lengths. */

export const fmtTrack = (s: number) => `${Math.floor(s / 60)}:${String(Math.round(s % 60)).padStart(2, '0')}`

export function albumLength(a: Album) {
  // A server album from a list: its total, known before its tracks.
  const total = a.tracks.length ? a.tracks.reduce((t, x) => t + x.duration, 0) : (a.server?.durationMs ?? 0) / 1000
  const m = Math.round(total / 60)
  return m >= 60 ? `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, '0')}` : `${m} min`
}

/** Number of tracks, known before the tracks themselves on a server album from a list. */
export const trackCount = (a: Album) => (a.tracks.length || a.server?.trackCount) ?? 0
