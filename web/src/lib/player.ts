import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import type Hls from 'hls.js/light'
import type { Album } from '../data/music'
import { invalidate } from '../api/store'
import { api } from './api'
import { musicRecentResource, toAlbum } from './music'

/**
 * Music playback shared by every page and the mini-player.
 * A server album plays for real: one playback session per track, its file
 * read directly or converted by the server (HLS), in a single <audio>.
 * The demo's fictional albums advance on a timer, no audio is decoded.
 */
export type Player = {
  album: Album | null
  index: number
  playing: boolean
  volume: number
  /** The current track could not be played (a server album). */
  failed: boolean
  play: (album: Album, index?: number) => void
  toggle: () => void
  next: () => void
  prev: () => void
  seek: (seconds: number) => void
  setVolume: (v: number) => void
  close: () => void
}

export const PlayerContext = createContext<Player | null>(null)

/*
 * Seconds into the current track, apart from the player: it moves four times a second, and only
 * what shows it (the mini-player's clock and bar) should draw again, not the shell and every page.
 */
let position = 0
const positionSubs = new Set<() => void>()
function setPosition(s: number) {
  if (s === position) return
  position = s
  for (const fn of positionSubs) fn()
}
const subscribePosition = (fn: () => void) => {
  positionSubs.add(fn)
  return () => positionSubs.delete(fn)
}
export const usePlayerPosition = () => useSyncExternalStore(subscribePosition, () => position)

export function usePlayer() {
  const p = useContext(PlayerContext)
  if (!p) throw new Error('usePlayer outside PlayerContext') // i18n-ignore: developer error
  return p
}

/**
 * What plays after a track, when something other than its album decides it
 * (YouTube Music's queue, ADR 0051): true when it takes over.
 */
let afterTrack: ((album: Album, index: number) => boolean) | null = null
export function setAfterTrack(fn: typeof afterTrack) {
  afterTrack = fn
}

type Delivery = { protocol: 'http_range' | 'hls_fmp4'; url: string }
type Session = { id: string; delivery: Delivery; timeline_offset_ms?: number }

const stamp = () => new Date().toISOString()

/** The last position, then the end of the session (a conversion stops). */
function closeSession(id: string, positionMs: number, seq: number) {
  void api(`/api/v1/playback/sessions/${id}/progress`, { method: 'PUT', body: { position_ms: positionMs, state: 'paused', seq, client_event_at: stamp() } })
    .catch(() => {})
    .finally(() => {
      invalidate(musicRecentResource)
      void api(`/api/v1/playback/sessions/${id}`, { method: 'DELETE' }).catch(() => {})
    })
}

export function usePlayerState(): Player {
  const [album, setAlbum] = useState<Album | null>(null)
  const [index, setIndex] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [volume, setVolume] = useState(0.8)
  const [failed, setFailed] = useState(false)
  // Which track to (re)open, and from where: a new value opens a new session.
  const [open, setOpen] = useState<{ k: number; start: number } | null>(null)
  // Latest values for the timer and the callbacks, synced after each render.
  const state = useRef({ album, index })
  useLayoutEffect(() => {
    state.current = { album, index }
  })
  const audio = useRef<HTMLAudioElement | null>(null)
  const hls = useRef<Hls | null>(null)
  const live = useRef({ sessionId: '', seq: 0, offset: 0, protocol: '' as Delivery['protocol'] | '' })

  const server = !!album?.server

  const next = useCallback(() => {
    const { album: a, index: i } = state.current
    if (!a) return
    if (afterTrack?.(a, i)) {
      audio.current?.pause()
      return
    }
    // A missing file is skipped, not played.
    let j = i + 1
    while (j < a.tracks.length && a.tracks[j].available === false) j++
    if (j < a.tracks.length) {
      setIndex(j)
      setPosition(0)
      if (a.server) setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: 0 }))
    } else {
      setPlaying(false)
      setPosition(0)
      setIndex(0)
      audio.current?.pause()
    }
  }, [])

  /* ---------- The demo: a clock ---------- */
  useEffect(() => {
    if (!playing || !album || album.server) return
    const id = window.setInterval(() => {
      const { album: a, index: i } = state.current
      const p = position
      const len = a?.tracks[i]?.duration ?? 0
      if (p + 0.5 >= len) next()
      else setPosition(p + 0.5)
    }, 500)
    return () => window.clearInterval(id)
  }, [playing, album, next])

  /* ---------- A server album: one <audio>, one session per track ---------- */
  const el = useCallback(() => {
    if (!audio.current) {
      const a = new Audio()
      a.preload = 'auto'
      a.addEventListener('timeupdate', () => setPosition(a.currentTime + live.current.offset))
      a.addEventListener('play', () => setPlaying(true))
      a.addEventListener('pause', () => setPlaying(false))
      a.addEventListener('ended', () => next())
      a.addEventListener('error', () => setFailed(true))
      audio.current = a
    }
    return audio.current
  }, [next])

  const finish = useCallback(() => {
    const L = live.current
    if (L.sessionId) closeSession(L.sessionId, Math.round(position * 1000), ++L.seq)
    L.sessionId = ''
  }, [])

  useEffect(() => {
    const a = state.current.album
    const track = a?.tracks[state.current.index]
    if (!open || !a?.server || (!track?.id && !track?.url)) return
    const run = { live: true }
    const v = el()
    finish()
    setFailed(false)
    if (track.url) {
      // A passing song: the file itself, no session (nor history).
      hls.current?.destroy()
      hls.current = null
      Object.assign(live.current, { sessionId: '', seq: 0, protocol: 'http_range', offset: 0 })
      v.src = track.url
      v.currentTime = open.start
      void v.play().catch(() => setPlaying(false))
      return
    }
    void (async () => {
      try {
        const [{ capabilitiesFor }, { profile }] = await Promise.all([import('../features/player/capabilities'), import('../features/player/serverPlayback')])
        const capabilities = await capabilitiesFor('original', profile())
        const s = await api<Session>('/api/v1/playback/sessions', {
          method: 'POST',
          body: { item_id: track.id, start_position_ms: Math.round(open.start * 1000), quality: 'original', capabilities },
        })
        if (!run.live) {
          void api(`/api/v1/playback/sessions/${s.id}`, { method: 'DELETE' }).catch(() => {})
          return
        }
        const L = live.current
        L.sessionId = s.id
        L.seq = 0
        L.protocol = s.delivery.protocol
        L.offset = s.delivery.protocol === 'hls_fmp4' ? (s.timeline_offset_ms ?? 0) / 1000 : 0
        if (s.delivery.protocol === 'http_range') {
          hls.current?.destroy()
          hls.current = null
          v.src = s.delivery.url
          v.currentTime = open.start
        } else {
          const { default: H } = await import('hls.js/light') // i18n-ignore: module name
          if (!H.isSupported()) v.src = s.delivery.url
          else {
            if (!hls.current) {
              hls.current = new H({ maxBufferLength: 60 })
              hls.current.attachMedia(v)
            }
            hls.current.loadSource(s.delivery.url)
          }
        }
        await v.play().catch(() => setPlaying(false))
      } catch {
        if (run.live) {
          setFailed(true)
          setPlaying(false)
        }
      }
    })()
    return () => {
      run.live = false
    }
  }, [open, el, finish])

  // Progress every 10 s while playing, and at each pause: « Écoutés récemment » and the history follow.
  useEffect(() => {
    const L = live.current
    if (!server || !L.sessionId) return
    const report = (st: 'playing' | 'paused') =>
      void api(`/api/v1/playback/sessions/${L.sessionId}/progress`, {
        method: 'PUT',
        body: { position_ms: Math.round(position * 1000), state: st, seq: ++L.seq, client_event_at: stamp() },
      }).catch(() => {})
    report(playing ? 'playing' : 'paused')
    if (!playing) return
    const id = window.setInterval(() => report('playing'), 10_000)
    return () => window.clearInterval(id)
  }, [server, playing])

  useEffect(() => {
    if (audio.current) audio.current.volume = volume
  }, [volume])

  // The page goes away (a reload, a closed tab): the session ends with it.
  useEffect(() => {
    const bye = () => finish()
    window.addEventListener('pagehide', bye)
    return () => window.removeEventListener('pagehide', bye)
  }, [finish])

  const play = useCallback((a: Album, i = 0) => {
    // A server album from a list has no tracks yet: read them, then play.
    if (a.server && a.tracks.length === 0) {
      void api(`/api/v1/music/albums/${encodeURIComponent(a.id)}`)
        .then((d) => {
          const full = toAlbum(d as Parameters<typeof toAlbum>[0])
          setAlbum(full)
          setIndex(Math.min(i, Math.max(0, full.tracks.length - 1)))
          setPosition(0)
          setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: 0 }))
        })
        .catch(() => setFailed(true))
      return
    }
    setAlbum(a)
    setIndex(i)
    setPosition(0)
    if (a.server) setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: 0 }))
    else setPlaying(true)
  }, [])

  const toggle = useCallback(() => {
    if (!state.current.album?.server) return setPlaying((p) => !p)
    const v = audio.current
    if (!v) return
    if (!live.current.sessionId) return setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: position }))
    if (v.paused) void v.play().catch(() => setPlaying(false))
    else v.pause()
  }, [])

  // Back to the start of the track, or to the previous one when already near it.
  const prev = useCallback(() => {
    const { album: a, index: i } = state.current
    const j = position <= 3 ? Math.max(0, i - 1) : i
    setIndex(j)
    setPosition(0)
    if (a?.server) {
      if (j === i && live.current.protocol === 'http_range' && audio.current) audio.current.currentTime = 0
      else setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: 0 }))
    }
  }, [])

  const seek = useCallback((s: number) => {
    setPosition(s)
    if (!state.current.album?.server) return
    // The file itself: move in it. A conversion: a new one from there.
    if (live.current.protocol === 'http_range' && audio.current) audio.current.currentTime = s
    else setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: s }))
  }, [])

  const close = useCallback(() => {
    finish()
    hls.current?.destroy()
    hls.current = null
    if (audio.current) {
      audio.current.pause()
      audio.current.removeAttribute('src')
      audio.current.load()
    }
    setOpen(null)
    setPlaying(false)
    setAlbum(null)
  }, [finish])

  return useMemo(
    () => ({ album, index, playing, volume, failed, play, toggle, next, prev, seek, setVolume, close }),
    [album, index, playing, volume, failed, play, toggle, next, prev, seek, close],
  )
}
