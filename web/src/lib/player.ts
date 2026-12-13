import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import type Hls from 'hls.js/light'
import type { Album } from '../data/music'
import { invalidate } from '../api/store'
import { errorText } from '../api/errors'
import { toast } from '../design/primitives/toast'
import { api, ApiError } from './api'
import { musicRecentResource, toAlbum } from './music'
import { asAlbum, firstOf, gainFactor, itemKey, movedOrder, nextToPrepare, PREVIOUS_WINDOW_S, previousOf, queueApi, stepFrom, waitPassing } from './musicQueue'
import type { Queue, QueueItem, QueueKind, Repeat, Report, Song } from './musicQueue'
import { musicQueueResource, takeQueueEvents } from './musicQueueEvents'
import type { QueueEvent } from './musicQueueEvents'
import { watch } from '../api/store'

/**
 * Music playback shared by every page and the mini-player.
 * A server album plays for real: one playback session per track, its file
 * read directly or converted by the server (HLS), in a single <audio>.
 * The demo's fictional albums advance on a timer, no audio is decoded.
 *
 * With a server that keeps queues (ADR 0057), what follows is the server's to
 * say: the album or playlist, then the radio « mêmes goûts » when autoplay
 * allows it. The player plays one song of the queue at a time, moves on at once
 * from what it holds and reports what it played; the server's answer prevails.
 */
export type Player = {
  album: Album | null
  index: number
  playing: boolean
  volume: number
  /** The current track could not be played (a server album). */
  failed: boolean
  /** The server's queue while it is what plays; null for an album played here alone (an older server, the demo). */
  queue: Queue | null
  /** An album or a playlist from a track; `shuffle` mixes it from the start. */
  play: (album: Album, index?: number, opts?: { shuffle?: boolean }) => void
  /**
   * Starts a YouTube song (its radio follows) or a YouTube playlist on the server's queue;
   * false when the server keeps no queue, and the caller plays as before.
   */
  startQueue: (kind: QueueKind, id: string, opts?: { start?: string; song?: Song }) => Promise<boolean>
  /** Autoplay, shuffle or repeat for this listening; all but `repeat: one` become the account's too. */
  setQueue: (s: { autoplay?: boolean; shuffle?: boolean; repeat?: Repeat }) => void
  /** « J'aime » on the song playing, or taking it back. */
  like: () => void
  /** « Pas ce titre »: never again in this account's radio, and the next song at once. */
  notThis: () => void
  /** « Lire ensuite » (`next`) or « Ajouter à la file » (`last`) on the server's queue. */
  queueAdd: (mode: 'next' | 'last', songs: ({ track_id: string } | Song)[]) => Promise<void>
  /** Takes a coming song out of the queue. */
  queueRemove: (itemId: string) => void
  /** Moves a coming song one place up (-1) or down (1). */
  queueMove: (itemId: string, by: -1 | 1) => void
  /** Empties what comes after the song playing. */
  queueClear: () => void
  /** « Reprendre la musique » from another device (`from`), or « Écouter sur… » it (`to`): the music stops here. */
  transfer: (dir: 'from' | 'to', deviceId: string) => Promise<void>
  /** The sleep timer (lot 5): when the music stops, or at the end of the song; null when off. */
  sleep: Sleep | null
  /** Minutes from now, `song` for the end of this song, null to turn it off. */
  setSleep: (s: number | 'song' | null) => void
  toggle: () => void
  next: () => void
  prev: () => void
  seek: (seconds: number) => void
  setVolume: (v: number) => void
  close: () => void
}

export type Sleep = { at: number } | { song: true }

/** How long the music fades out when the sleep timer ends (lot 5). */
const SLEEP_FADE_MS = 8000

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
/** How long before a song's end the next one is loaded (lot 4): as the queue's contract says (MusicQueueItem). */
const PREPARE_S = 30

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
  // What the <audio> plays at: the volume and the song's ReplayGain (lot 4).
  const levelRef = useRef(0.8)
  /** Loads the next song in a song's last seconds (lot 4); set after each render. */
  const prepareRef = useRef<(a: HTMLAudioElement) => void>(() => {})
  /** The song's stream broke off; `refused`: the browser could not use the file. Set after each render. */
  const lostRef = useRef<(refused?: boolean) => void>(() => {})
  // The sleep timer (lot 5); the ref for what runs at a song's end.
  const [sleep, setSleepState] = useState<Sleep | null>(null)
  const sleepRef = useRef<Sleep | null>(null)
  const hls = useRef<Hls | null>(null)
  const live = useRef({ sessionId: '', seq: 0, offset: 0, protocol: '' as Delivery['protocol'] | '' })

  const server = !!album?.server

  /* ---------- The server's queue ---------- */
  const [queue, setQueueState] = useState<Queue | null>(null)
  // `item`: the queue's id of the song playing (for the position); `key`: that song told apart from any other.
  const q = useRef<{ queue: Queue | null; ctx: Album | null; item: string; key: string; reports: number; run: number }>({ queue: null, ctx: null, item: '', key: '', reports: 0, run: 0 })
  const adopt = useCallback((next: Queue | null) => {
    q.current.queue = next
    setQueueState(next)
  }, [])
  const onEnded = useRef<() => void>(() => {})
  /** The latest step, for what runs later (a passing song refused, the end of a song). */
  const stepRef = useRef<(reason: Report['reason'], from?: QueueItem) => void>(() => {})

  /** A song of the queue, in the player: from the library through a session, or one that passes once ready. */
  const playItem = useCallback((it: QueueItem, start = 0) => {
    const Q = q.current
    const { album: a, index: i } = asAlbum(it, Q.ctx)
    const key = itemKey(it)
    Q.item = it.id
    Q.key = key
    setAlbum(a)
    setIndex(i)
    setPosition(start)
    setFailed(false)
    if (it.source === 'youtube' && !it.ready && it.video_id) {
      // The server brings the next passing song itself; one not there yet is waited for, never two asked at once.
      audio.current?.pause()
      void waitPassing(it.video_id, () => Q.key === key).then((ok) => {
        if (Q.key !== key) return
        if (ok) setOpen((o) => ({ k: (o?.k ?? 0) + 1, start }))
        else stepRef.current('skipped', it)
      })
      return
    }
    setOpen((o) => ({ k: (o?.k ?? 0) + 1, start }))
  }, [])

  /** Tells the server what was played; only the answer to the last report counts. */
  const report = useCallback(
    (r: Report) => {
      const Q = q.current
      const n = ++Q.reports
      void queueApi
        .advance([r])
        .then((answer) => {
          if (n !== Q.reports || !Q.queue) return
          adopt(answer)
          const now = answer.current
          if (!answer.ended && now && !now.unavailable && itemKey(now) !== Q.key) playItem(now)
        })
        .catch(() => {})
    },
    [adopt, playItem],
  )

  /** The song after: played at once from what the player holds, then told to the server. */
  const step = useCallback(
    (reason: Report['reason'], from?: QueueItem) => {
      const Q = q.current
      if (!Q.queue) return
      const cur = from ?? Q.queue.current ?? undefined
      const played = Math.round(position * 1000)
      const { queue: after, next } = stepFrom(Q.queue, cur)
      adopt(after)
      if (next) playItem(next)
      else {
        // Nothing held: the music waits at the end; the server's answer may still bring the radio.
        Q.item = ''
        Q.key = ''
        audio.current?.pause()
        setPlaying(false)
      }
      if (cur) report({ item_id: cur.id, reason, played_ms: played, at: stamp(), ...(next ? { next_item_id: next.id } : {}) })
    },
    [adopt, playItem, report],
  )
  useLayoutEffect(() => {
    stepRef.current = step
  })

  const next = useCallback(() => {
    if (q.current.queue) return stepRef.current('skipped')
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

  // The end of a song: the queue's next one (or the same, repeated), else the album's.
  useLayoutEffect(() => {
    onEnded.current = () => {
      if (sleepRef.current && 'song' in sleepRef.current) {
        // « À la fin du titre »: the music stops here; the queue stays where it is.
        sleepRef.current = null
        setSleepState(null)
        setPlaying(false)
        return
      }
      const Q = q.current
      if (!Q.queue) return next()
      if (Q.queue.settings.repeat === 'one') {
        // Repeated by the player itself, with no report while it lasts.
        if (live.current.protocol === 'http_range' && audio.current) {
          audio.current.currentTime = 0
          void audio.current.play().catch(() => setPlaying(false))
        } else setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: 0 }))
        return
      }
      stepRef.current('ended')
    }
  })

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
  /** An <audio> whose events count only while it is the one playing (the next song waits in another, lot 4). */
  const makeAudio = useCallback(() => {
    const a = new Audio()
    a.preload = 'auto'
    a.volume = levelRef.current
    const mine = () => audio.current === a
    a.addEventListener('timeupdate', () => {
      // Emptied to be opened again: its zero is not the song's place.
      if (!mine() || a.readyState === 0) return
      setPosition(a.currentTime + live.current.offset)
      prepareRef.current(a)
    })
    a.addEventListener('play', () => mine() && setPlaying(true))
    a.addEventListener('pause', () => mine() && setPlaying(false))
    a.addEventListener('ended', () => mine() && onEnded.current())
    a.addEventListener('error', () => {
      if (!mine()) return
      // Not decoded: the same file again would not be either. Anything else may be a session that ended.
      if (a.error?.code === 3) setFailed(true)
      else lostRef.current(a.error?.code === 4)
    })
    return a
  }, [])
  const el = useCallback(() => {
    if (!audio.current) audio.current = makeAudio()
    return audio.current
  }, [makeAudio])

  /*
   * Without a blank (lot 4): in a song's last seconds, the next one's session
   * is opened and its file loaded in a second <audio>; at the end, that one
   * plays at once. Only for a file read as it is (http_range): a stream being
   * transcoded starts as it always did.
   */
  const prepared = useRef<{ trackId: string; el: HTMLAudioElement; sessionId: string } | null>(null)
  const preparing = useRef('')
  const dropPrepared = useCallback(() => {
    const P = prepared.current
    prepared.current = null
    preparing.current = ''
    if (!P) return
    P.el.removeAttribute('src')
    P.el.load()
    void api(`/api/v1/playback/sessions/${P.sessionId}`, { method: 'DELETE' }).catch(() => {})
  }, [])
  useLayoutEffect(() => {
    prepareRef.current = (a) => {
      if (live.current.protocol !== 'http_range' || !Number.isFinite(a.duration) || a.duration - a.currentTime > PREPARE_S) return
      const Q = q.current
      const trackId = nextToPrepare(Q.queue, state.current.album, state.current.index)
      if (!trackId || preparing.current === trackId) return
      dropPrepared()
      preparing.current = trackId
      void (async () => {
        try {
          const [{ capabilitiesFor }, { profile }] = await Promise.all([import('../features/player/capabilities'), import('../features/player/serverPlayback')])
          const capabilities = await capabilitiesFor('original', profile())
          const s = await api<Session>('/api/v1/playback/sessions', { method: 'POST', body: { item_id: trackId, start_position_ms: 0, quality: 'original', capabilities } })
          if (preparing.current !== trackId || s.delivery.protocol !== 'http_range') {
            void api(`/api/v1/playback/sessions/${s.id}`, { method: 'DELETE' }).catch(() => {})
            return
          }
          const v = makeAudio()
          v.src = s.delivery.url
          v.load()
          prepared.current = { trackId, el: v, sessionId: s.id }
        } catch {
          /* the next song opens as it always did */
        }
      })()
    }
  })

  const finish = useCallback(() => {
    const L = live.current
    if (L.sessionId) closeSession(L.sessionId, Math.round(position * 1000), ++L.seq)
    L.sessionId = ''
  }, [])

  /*
   * A stream that broke off: a pause longer than the session's life (5 min),
   * a cut, a server restarted. The server says what became of the session:
   * the song opens again where it was, a few times at most, unless an
   * administrator stopped it.
   */
  const asking = useRef('')
  const again = useRef<(() => boolean) | null>(null)
  useLayoutEffect(() => {
    lostRef.current = (refused) => {
      const L = live.current
      const id = L.sessionId
      // A passing song has no session to ask about: its file is missing.
      if (!id) return setFailed(true)
      if (asking.current === id) return
      asking.current = id
      void (async () => {
        // Apart from the first load, and already here: it came with serverPlayback when the song opened.
        const { askSession, fewTimes, STOPPED } = await import('./playbackSession')
        const got = await askSession<Session>(id, () => L.sessionId === id)
        if (asking.current === id) asking.current = ''
        if (!got) return
        const a = audio.current
        if (got.is === 'live' && refused) return setFailed(true)
        // Read before: taking its stream away pauses the element.
        const paused = a?.paused
        hls.current?.destroy()
        hls.current = null
        finish()
        // Paused meanwhile: nothing starts by itself, the play button opens the song again (toggle).
        if (got.is !== 'stopped' && paused) return
        if (got.is === 'live' || got.is === 'ended') {
          if ((again.current ??= fewTimes())()) return setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: position }))
        }
        a?.pause()
        setPlaying(false)
        if (got.is === 'stopped') toast(errorText(new ApiError(409, STOPPED, ''), 'playback'))
        else setFailed(true)
      })()
    }
  })

  useEffect(() => {
    const a = state.current.album
    const track = a?.tracks[state.current.index]
    if (!open || !a?.server || (!track?.id && !track?.url)) return
    const run = { live: true }
    const P = prepared.current
    // One that broke while it waited (a long pause near a song's end) is opened again instead.
    if (P && P.trackId === track.id && open.start === 0 && !P.el.error) {
      // The next song is loaded already: it plays at once, in place of the one that ended.
      prepared.current = null
      preparing.current = ''
      finish()
      setFailed(false)
      const old = audio.current
      audio.current = P.el
      P.el.volume = levelRef.current
      Object.assign(live.current, { sessionId: P.sessionId, seq: 0, protocol: 'http_range', offset: 0 })
      void P.el.play().catch(() => setPlaying(false))
      if (old) {
        old.pause()
        old.removeAttribute('src')
        old.load()
      }
      return
    }
    if (P) dropPrepared()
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
              // It stops reading for good on a fatal error: without this, the song froze, shown as playing.
              hls.current.on(H.Events.ERROR, (_, d) => d.fatal && lostRef.current())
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
  }, [open, el, finish, dropPrepared])

  // Progress every 10 s while playing, and at each pause: « Écoutés récemment » and the history follow.
  useEffect(() => {
    const L = live.current
    if (!server || !L.sessionId) return
    const report = (st: 'playing' | 'paused') => {
      const id = L.sessionId
      if (!id) return
      void api(`/api/v1/playback/sessions/${id}/progress`, {
        method: 'PUT',
        body: { position_ms: Math.round(position * 1000), state: st, seq: ++L.seq, client_event_at: stamp() },
      }).catch((e) => {
        // Ended by the server (session_ended, session_stopped): what is left is only what the browser holds.
        if (e instanceof ApiError && e.code.startsWith('session_') && L.sessionId === id) lostRef.current()
      })
    }
    report(playing ? 'playing' : 'paused')
    if (!playing) return
    const id = window.setInterval(() => report('playing'), 10_000)
    return () => window.clearInterval(id)
  }, [server, playing])

  // Where the song is, every 10 s while it plays and at a pause: another device resumes there.
  const queued = !!queue
  useEffect(() => {
    if (!queued) return
    const tell = () => {
      const Q = q.current
      if (Q.queue && Q.item) void queueApi.position(Q.item, position * 1000).catch(() => {})
    }
    tell()
    if (!playing) return
    const id = window.setInterval(tell, 10_000)
    return () => window.clearInterval(id)
  }, [queued, playing])

  // Another device changed this queue (« Écouter sur… », an edit): read it again and follow it.
  useEffect(() => {
    if (!queued) return
    // The event is told before the queue is read again: kept until the new version arrives.
    const held: { ev: QueueEvent | null } = { ev: null }
    return watch(musicQueueResource, [], (snap) => {
      const Q = q.current
      const told = takeQueueEvents()
      if (!Q.queue) return
      // Every device of the account is told; only this one's events count here.
      for (const e of told) if (e.device_id === Q.queue.device_id) held.ev = e
      const ev = held.ev
      if (ev?.reason === 'moved_away') {
        // The music went to another device: it stops here.
        Q.item = ''
        Q.key = ''
        held.ev = null
        audio.current?.pause()
        dropPrepared()
        adopt(null)
        return
      }
      const fresh = snap.data
      if (!fresh || fresh.version <= Q.queue.version) return
      const why = ev?.reason
      held.ev = null
      adopt(fresh)
      const now = fresh.current
      // A queue sent here (« Écouter sur… ») resumes where it was on the other device.
      if (!fresh.ended && now && !now.unavailable && itemKey(now) !== Q.key) playItem(now, why === 'transferred' ? (fresh.position_ms ?? 0) / 1000 : 0)
    })
  }, [queued, adopt, playItem, dropPrepared])

  // The volume chosen, brought down by the song's ReplayGain: every song as loud as the others (lot 4).
  const gain = album?.tracks[index]?.gain
  const level = volume * gainFactor(gain)
  useEffect(() => {
    levelRef.current = level
    if (audio.current) audio.current.volume = level
  }, [level])

  // The page goes away (a reload, a closed tab): the session ends with it.
  useEffect(() => {
    const bye = () => {
      const Q = q.current
      if (Q.queue && Q.item) queueApi.positionOnLeave(Q.item, position * 1000)
      finish()
      dropPrepared()
    }
    window.addEventListener('pagehide', bye)
    return () => window.removeEventListener('pagehide', bye)
  }, [finish, dropPrepared])

  // The shell goes (a film opens, the account signs out): the music stops with its controls, its place kept.
  useEffect(
    () => () => {
      const Q = q.current
      if (Q.queue && Q.item) void queueApi.position(Q.item, position * 1000).catch(() => {})
      Q.run++
      Q.item = ''
      Q.key = ''
      finish()
      dropPrepared()
      hls.current?.destroy()
      hls.current = null
      const a = audio.current
      audio.current = null
      if (!a) return
      a.pause()
      a.removeAttribute('src')
      a.load()
    },
    [finish, dropPrepared],
  )

  /** A fresh queue from the server: its first song plays; false when it has none to play. */
  const begin = useCallback(
    (fresh: Queue, ctx: Album | null) => {
      const first = firstOf(fresh)
      if (!first) return false
      q.current.ctx = ctx
      q.current.reports++
      adopt(fresh)
      playItem(first)
      return true
    },
    [adopt, playItem],
  )

  const startQueue = useCallback(
    async (kind: QueueKind, id: string, opts: { start?: string; song?: Song } = {}) => {
      const run = ++q.current.run
      try {
        const fresh = await queueApi.start(kind, id, opts)
        if (!fresh) return false
        if (run !== q.current.run) return true // something else was started meanwhile
        return begin(fresh, null)
      } catch {
        return false
      }
    },
    [begin],
  )

  const playHere = useCallback((a: Album, i: number) => {
    q.current.run++
    q.current.item = ''
    q.current.key = ''
    if (q.current.queue) adopt(null)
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
  }, [adopt])

  const play = useCallback(
    (a: Album, i = 0, opts: { shuffle?: boolean } = {}) => {
      // A passing song, an album of one from the queue, the demo: played here, as before.
      if (!a.server || a.id.startsWith('yt:') || a.id.startsWith('queue:')) return playHere(a, i)
      const run = ++q.current.run
      void (async () => {
        try {
          // The album's tracks, for the page to mark the one playing.
          let ctx = a
          if (a.tracks.length === 0 && !a.id.startsWith('pll_')) ctx = toAlbum(await api(`/api/v1/music/albums/${encodeURIComponent(a.id)}`))
          const kind: QueueKind = a.id.startsWith('pll_') ? 'playlist' : 'album'
          const start = opts.shuffle ? undefined : ctx.tracks[i]?.id
          const fresh = await queueApi.start(kind, a.id, { start, ...(opts.shuffle ? { shuffle: true } : {}) })
          if (run !== q.current.run) return
          if (!fresh || !begin(fresh, ctx)) playHere(ctx, opts.shuffle ? Math.floor(Math.random() * Math.max(1, ctx.tracks.length)) : i)
        } catch {
          if (run === q.current.run) playHere(a, i)
        }
      })()
    },
    [begin, playHere],
  )

  const toggle = useCallback(() => {
    if (!state.current.album?.server) return setPlaying((p) => !p)
    const v = audio.current
    if (!v) {
      // A queue found on arrival (lot 5): the song opens where it was left.
      const cur = q.current.queue?.current
      if (cur && !cur.unavailable) playItem(cur, position)
      return
    }
    // A passing song plays from its address, without a session: open when the player holds that address.
    const url = state.current.album.tracks[state.current.index]?.url
    const opened = url ? v.src === new URL(url, window.location.href).href : !!live.current.sessionId
    if (!opened || v.error) return setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: position }))
    if (v.paused) void v.play().catch(() => setPlaying(false))
    else v.pause()
  }, [playItem])

  // Back to the start of the track, or to the previous one when already near it.
  const prev = useCallback(() => {
    const Q = q.current
    if (Q.queue) {
      const back = position <= PREVIOUS_WINDOW_S ? previousOf(Q.queue) : null
      if (back) {
        const cur = Q.queue.current
        const played = Math.round(position * 1000)
        adopt(back.queue)
        playItem(back.prev)
        if (cur) report({ item_id: cur.id, reason: 'previous', played_ms: played, at: stamp(), next_item_id: back.prev.id })
        return
      }
      // After 3 s: the song again from its start, with no report.
      setPosition(0)
      if (live.current.protocol === 'http_range' && audio.current) audio.current.currentTime = 0
      else setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: 0 }))
      return
    }
    const { album: a, index: i } = state.current
    const j = position <= 3 ? Math.max(0, i - 1) : i
    setIndex(j)
    setPosition(0)
    if (a?.server) {
      if (j === i && live.current.protocol === 'http_range' && audio.current) audio.current.currentTime = 0
      else setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: 0 }))
    }
  }, [adopt, playItem, report])

  const setQueue = useCallback(
    (ch: { autoplay?: boolean; shuffle?: boolean; repeat?: Repeat }) => {
      const Q = q.current
      if (!Q.queue) return
      // Shown at once, kept by the server; its answer counts only if nothing moved meanwhile.
      adopt({ ...Q.queue, settings: { ...Q.queue.settings, ...ch } })
      const n = ++Q.reports
      void queueApi
        .set(ch)
        .then((answer) => {
          if (n === Q.reports && Q.queue && answer.current && itemKey(answer.current) === Q.key) adopt(answer)
        })
        .catch(() => {})
    },
    [adopt],
  )

  const like = useCallback(() => {
    const Q = q.current
    const cur = Q.queue?.current
    if (!Q.queue || !cur) return
    const liked = !cur.liked
    adopt({ ...Q.queue, current: { ...cur, liked } })
    void queueApi.feedback(liked ? 'like' : 'unlike', cur).catch(() => {})
  }, [adopt])

  const notThis = useCallback(() => {
    const cur = q.current.queue?.current
    if (!cur) return
    void queueApi.feedback('not_this', cur).catch(() => {})
    stepRef.current('skipped')
  }, [])

  /** The server's answer to an edit: shown, and the song it says plays now if it changed. */
  const edited = useCallback(
    (answer: Queue) => {
      const Q = q.current
      if (!Q.queue) return
      Q.reports++
      adopt(answer)
      const now = answer.current
      if (!answer.ended && now && !now.unavailable && itemKey(now) !== Q.key) playItem(now)
    },
    [adopt, playItem],
  )

  const queueAdd = useCallback(
    async (mode: 'next' | 'last', songs: ({ track_id: string } | Song)[]) => {
      const Q = q.current
      if (!Q.queue || songs.length === 0) return
      edited(await queueApi.add(Q.queue.version, mode, songs))
    },
    [edited],
  )

  const queueRemove = useCallback(
    (itemId: string) => {
      const Q = q.current
      if (!Q.queue) return
      // Shown at once; the server's answer puts it right.
      adopt({ ...Q.queue, upcoming: Q.queue.upcoming.filter((x) => x.id !== itemId) })
      void queueApi.remove(Q.queue.version, itemId).then(edited, () => {})
    },
    [adopt, edited],
  )

  const queueMove = useCallback(
    (itemId: string, by: -1 | 1) => {
      const Q = q.current
      const ids = Q.queue && movedOrder(Q.queue.upcoming, itemId, by)
      if (!Q.queue || !ids) return
      const byId = new Map(Q.queue.upcoming.map((x) => [x.id, x]))
      const moved = ids.map((x) => byId.get(x)!)
      adopt({ ...Q.queue, upcoming: [...moved, ...Q.queue.upcoming.filter((x) => !ids.includes(x.id))] })
      void queueApi.order(Q.queue.version, ids).then(edited, () => {})
    },
    [adopt, edited],
  )

  const queueClear = useCallback(() => {
    const Q = q.current
    if (!Q.queue) return
    adopt({ ...Q.queue, upcoming: [] })
    void queueApi.clear(Q.queue.version).then(edited, () => {})
  }, [adopt, edited])

  const transfer = useCallback(
    async (dir: 'from' | 'to', deviceId: string) => {
      const Q = q.current
      // Sent away: the other device starts where the song is now, not where it was last told.
      if (dir === 'to' && Q.queue && Q.item) await queueApi.position(Q.item, position * 1000).catch(() => {})
      const answer = await queueApi.transfer(dir, deviceId)
      Q.reports++
      if (dir === 'to') {
        // Gone to the other device: it stops here (the event `moved_away` says the same, later).
        Q.item = ''
        Q.key = ''
        audio.current?.pause()
        dropPrepared()
        adopt(null)
        return
      }
      adopt(answer)
      const now = answer.current
      if (!answer.ended && now && !now.unavailable) playItem(now, (answer.position_ms ?? 0) / 1000)
    },
    [adopt, playItem, dropPrepared],
  )

  const seek = useCallback((s: number) => {
    setPosition(s)
    if (!state.current.album?.server) return
    // The file itself: move in it. A conversion: a new one from there.
    if (live.current.protocol === 'http_range' && audio.current) audio.current.currentTime = s
    else setOpen((o) => ({ k: (o?.k ?? 0) + 1, start: s }))
  }, [])

  const close = useCallback(() => {
    const Q = q.current
    if (Q.queue && Q.item) void queueApi.position(Q.item, position * 1000).catch(() => {})
    Q.run++
    Q.item = ''
    Q.key = ''
    adopt(null)
    finish()
    dropPrepared()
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
  }, [finish, adopt, dropPrepared])

  /*
   * Back on the site (lot 5): this device's queue, if one waits, is shown in
   * the mini player at the song and the place it was left, paused; the play
   * button resumes it. Nothing plays by itself.
   */
  useEffect(() => {
    const run = { on: true }
    void queueApi
      .keeps()
      .then((ok) => (ok ? queueApi.get() : undefined))
      .then((found) => {
        const cur = found?.current
        if (!run.on || !found || found.ended || !cur || cur.unavailable || state.current.album || q.current.queue) return
        const Q = q.current
        adopt(found)
        Q.item = cur.id
        Q.key = itemKey(cur)
        const { album: a, index: i } = asAlbum(cur, null)
        setAlbum(a)
        setIndex(i)
        setPosition((found.position_ms ?? 0) / 1000)
      })
      .catch(() => {})
    return () => {
      run.on = false
    }
  }, [adopt])

  /* ---------- The sleep timer (lot 5) ---------- */
  const setSleep = useCallback((s: number | 'song' | null) => {
    const next: Sleep | null = s === null ? null : s === 'song' ? { song: true } : { at: Date.now() + s * 60_000 }
    sleepRef.current = next
    setSleepState(next)
  }, [])
  // The time is up: the music fades out over a few seconds, then pauses; the volume comes back for next time.
  const sleepAt = sleep && 'at' in sleep ? sleep.at : 0
  useEffect(() => {
    if (!sleepAt) return
    const fade = { id: 0 }
    const end = window.setTimeout(() => {
      const v = audio.current
      const from = levelRef.current
      const t0 = Date.now()
      fade.id = window.setInterval(() => {
        const k = Math.max(0, 1 - (Date.now() - t0) / SLEEP_FADE_MS)
        if (v) v.volume = from * k
        if (k > 0) return
        window.clearInterval(fade.id)
        if (v) {
          v.pause()
          v.volume = levelRef.current
        } else setPlaying(false)
        sleepRef.current = null
        setSleepState(null)
      }, 100)
    }, Math.max(0, sleepAt - Date.now() - SLEEP_FADE_MS))
    return () => {
      window.clearTimeout(end)
      window.clearInterval(fade.id)
      if (audio.current) audio.current.volume = levelRef.current
    }
  }, [sleepAt])

  // The system's controls (keyboard media keys, headphones, the lock screen, the browser's own panel).
  const controls = useRef({ playing: false, toggle: () => {}, next: () => {}, prev: () => {}, seek: (_s: number) => {} })
  useLayoutEffect(() => {
    controls.current = { playing, toggle, next, prev, seek }
  })
  const track = album?.tracks[index]
  useEffect(() => {
    const ms = typeof navigator === 'undefined' ? undefined : navigator.mediaSession
    if (!ms || !album || !track || typeof MediaMetadata === 'undefined') return
    const cover = track.cover ?? album.cover
    ms.metadata = new MediaMetadata({
      title: track.title,
      artist: track.artist ?? album.artist,
      album: track.album ?? album.title,
      artwork: cover ? [{ src: new URL(cover, window.location.href).href, sizes: '512x512' }] : [],
    })
  }, [album, track])
  useEffect(() => {
    const ms = typeof navigator === 'undefined' ? undefined : navigator.mediaSession
    if (!ms) return
    ms.playbackState = album ? (playing ? 'playing' : 'paused') : 'none'
  }, [album, playing])
  const active = !!album
  useEffect(() => {
    const ms = typeof navigator === 'undefined' ? undefined : navigator.mediaSession
    if (!ms || !active) return
    const set = (action: MediaSessionAction, fn: MediaSessionActionHandler | null) => {
      try {
        ms.setActionHandler(action, fn)
      } catch {
        /* an action this browser does not know */
      }
    }
    set('play', () => !controls.current.playing && controls.current.toggle())
    set('pause', () => controls.current.playing && controls.current.toggle())
    set('nexttrack', () => controls.current.next())
    set('previoustrack', () => controls.current.prev())
    set('seekto', (d) => d.seekTime !== undefined && controls.current.seek(d.seekTime))
    return () => {
      for (const a of ['play', 'pause', 'nexttrack', 'previoustrack', 'seekto'] as MediaSessionAction[]) set(a, null)
      ms.metadata = null
    }
  }, [active])

  return useMemo(
    () => ({ album, index, playing, volume, failed, queue, play, startQueue, setQueue, like, notThis, queueAdd, queueRemove, queueMove, queueClear, transfer, sleep, setSleep, toggle, next, prev, seek, setVolume, close }),
    [album, index, playing, volume, failed, queue, play, startQueue, setQueue, like, notThis, queueAdd, queueRemove, queueMove, queueClear, transfer, sleep, setSleep, toggle, next, prev, seek, close],
  )
}
