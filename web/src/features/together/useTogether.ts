import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useNavigate } from 'react-router-dom'
import { useResourceIf } from '../../api/store'
import { ApiError } from '../../lib/api'
import { formatClock } from '../../i18n'
import { BEAT_MS, SEEK_SETTLE_MS, WAIT_COUNTS_MS, act, beat, clock, correction, current, expectedMs, hold, newer, onHeld, open, roomPath, roomResource, runsNow } from './together'
import type { Media, Reply } from './together'
import { togetherText } from './text'

/*
 * The player in a room (ADR 0064). The player keeps its own controls; this
 * hook sends what the person does there to the room, and sets the player on
 * the room: play or pause, a jump when it is far, a rate a little off when it
 * is near. Its own changes are not sent back.
 */

type Player = {
  /** What plays here; undefined outside a real file (the demo). */
  media?: Media
  /** The player's wish. */
  playing: boolean
  setPlaying: (v: boolean) => void
  /** Position, seconds. */
  position: number
  /** The position at this instant, when the player can read it (finer than position). */
  positionNow?: () => number
  /** Moves the player without telling the room (the room's own moves). */
  seekLocal: (seconds: number) => void
  waiting: boolean
  video?: HTMLVideoElement | null
  say: (text: string) => void
}

export type Together = {
  /** This tab is in a room, on what plays here. */
  active: boolean
  reply: Reply | null
  /** Opens a room on what plays, at the position. */
  start: () => Promise<void>
  /** The person moved: the room moves too. */
  userSeek: (seconds: number) => void
}

export function useTogether(p: Player, enabled: boolean): Together {
  const navigate = useNavigate()
  const d = togetherText()
  const held = useSyncExternalStore(onHeld, current, current)
  const roomId = enabled && p.media ? held?.room : undefined
  const snap = useResourceIf(!!roomId, roomResource, roomId ?? '')
  const [own, setOwn] = useState<Reply | null>(null)
  const reply = roomId ? newer(own?.room.id === roomId ? own : null, snap.data?.room.id === roomId ? snap.data : null) : null
  const room = reply?.room

  // The latest of everything, for the timers.
  const live = useRef(p)
  live.current = p
  const roomRef = useRef(room)
  roomRef.current = room
  /** The play state the room asked for: a change of the player's that differs is the person's. */
  const want = useRef<boolean | null>(null)

  const take = useCallback((r: Reply) => setOwn((o) => newer(o, r)), [])
  const fail = useCallback(
    (e: unknown) => {
      // The room closed, or this device was dropped (silent too long): out of it.
      if (e instanceof ApiError && (e.status === 404 || e.code === 'module_disabled')) hold(null)
    },
    [],
  )

  // A room that cannot be read is left.
  useEffect(() => {
    if (snap.status === 'error') fail(snap.error)
  }, [snap.status, snap.error, fail])

  // ---------- the room moves the player ----------
  const version = room?.version ?? 0
  const prev = useRef<typeof room>(undefined)
  useEffect(() => {
    const r = roomRef.current
    const me = live.current
    if (!r || !me.media || !roomId) return
    const before = prev.current
    prev.current = r

    // Another title or episode.
    if (r.media.item_id !== me.media.item_id) {
      if (held?.item === r.media.item_id) {
        // The room is where this tab last saw it: the person moved on here (next episode). The room follows.
        void act(roomId, { type: 'item', ...me.media, position_ms: me.position * 1000 })
          .then((x) => {
            hold({ room: roomId, item: x.room.media.item_id })
            take(x)
          })
          .catch(fail)
      } else {
        // The room moved: so does this player.
        hold({ room: roomId, item: r.media.item_id })
        navigate(roomPath(r.media, expectedMs(r, clock.now()) / 1000), { replace: true })
      }
      return
    }
    if (held?.item !== r.media.item_id) hold({ room: roomId, item: r.media.item_id })

    // What others did, said once.
    if (before && before.id === r.id) {
      const by = r.last_by
      const mine = r.members.find((m) => m.you)?.name
      if (r.waiting_for.length && r.waiting_for.join() !== before.waiting_for.join()) me.say(d.notice.waiting(d.list(r.waiting_for)))
      else if (!r.waiting_for.length && before.waiting_for.length && r.playing) me.say(d.notice.ready)
      else if (by && by !== mine) {
        if (r.playing !== before.playing) me.say(r.playing ? d.notice.played(by) : d.notice.paused(by))
        else if (Math.abs(r.position_ms - expectedMs(before, r.at_ms)) > 2000) me.say(d.notice.seeked(by, formatClock(r.position_ms / 1000)))
      }
      const ids = new Set(before.members.map((m) => m.id))
      const joined = r.members.find((m) => !ids.has(m.id) && !m.you)
      const left = before.members.find((m) => !r.members.some((x) => x.id === m.id))
      if (joined) me.say(d.notice.joined(joined.name))
      else if (left) me.say(d.notice.left(left.name))
    }

    // Play or pause as the room does; a resume announced ahead starts at its instant.
    const now = clock.now()
    const runs = runsNow(r, now)
    want.current = runs
    if (me.playing !== runs) me.setPlaying(runs)
    let timer: number | undefined
    if (r.playing && !runs) {
      timer = window.setTimeout(() => {
        want.current = true
        live.current.setPlaying(true)
      }, r.at_ms - now)
    }
    // Far from the room: jump.
    const gap = (me.positionNow?.() ?? me.position) * 1000 - expectedMs(r, now)
    if (Math.abs(gap) > 1500) me.seekLocal(expectedMs(r, now) / 1000)
    return () => window.clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [version, roomId])

  // ---------- the person moves the room ----------
  useEffect(() => {
    const r = roomRef.current
    if (!r || !roomId || want.current === null || p.playing === want.current) return
    want.current = p.playing
    void act(roomId, { type: p.playing ? 'play' : 'pause', position_ms: p.position * 1000 })
      .then(take)
      .catch(fail)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.playing])

  // A burst of jumps (a key held down) goes to the room as its last position only: the server takes 10 commands a
  // second per device and refuses the rest, which would leave the room on a position of the middle of the burst.
  const seekTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(seekTimer.current), [roomId])
  const userSeek = useCallback(
    (seconds: number) => {
      if (!roomId) return
      window.clearTimeout(seekTimer.current)
      seekTimer.current = window.setTimeout(() => {
        void act(roomId, { type: 'seek', position_ms: seconds * 1000 })
          .then(take)
          .catch(fail)
      }, SEEK_SETTLE_MS)
    },
    [roomId, take, fail],
  )

  // ---------- near the room: a rate a little off ----------
  useEffect(() => {
    if (!roomId) return
    const id = window.setInterval(() => {
      const r = roomRef.current
      const me = live.current
      const v = me.video
      if (!r || !v) return
      const now = clock.now()
      if (!runsNow(r, now) || !me.playing || me.waiting) {
        v.playbackRate = 1
        return
      }
      const c = correction((me.positionNow?.() ?? me.position) * 1000 - expectedMs(r, now), v.playbackRate !== 1)
      if (c.seek) me.seekLocal(expectedMs(r, now) / 1000)
      v.playbackRate = c.rate
    }, 500)
    return () => {
      window.clearInterval(id)
      if (live.current.video) live.current.video.playbackRate = 1
    }
  }, [roomId])

  // ---------- the heartbeat: here, and whether this device waits ----------
  const [waits, setWaits] = useState(false)
  useEffect(() => {
    if (!p.waiting) {
      setWaits(false)
      return
    }
    const id = window.setTimeout(() => setWaits(true), WAIT_COUNTS_MS)
    return () => window.clearTimeout(id)
  }, [p.waiting])
  useEffect(() => {
    if (!roomId) return
    const send = () =>
      void beat(roomId, live.current.position * 1000, waits)
        .then(take)
        .catch(fail)
    send()
    const id = window.setInterval(send, BEAT_MS)
    return () => window.clearInterval(id)
  }, [roomId, waits, take, fail])

  const start = useCallback(async () => {
    const me = live.current
    if (!me.media) return
    const r = await open(me.media, me.position * 1000, me.playing)
    want.current = null
    hold({ room: r.room.id, item: r.room.media.item_id })
    setOwn(r)
  }, [])

  return { active: !!room, reply, start, userSeek }
}
