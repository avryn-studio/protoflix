import { Captions, Pause, Play, RotateCcw, RotateCw, SkipForward, Square, Tv, Volume2, VolumeX, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { command, isSilent, letGo, otherDriver, positionOf, useActiveTarget } from '../../lib/remote'
import type { Command, RemoteTrack, Target } from '../../lib/remote'
import { useServerSession } from '../../lib/serverSession'
import { remoteText } from '../../lib/remoteText'
import { formatClock, t } from '../../i18n'
import styles from './RemoteBar.module.css'

/*
 * The TV's remote, at the bottom of every page while something is on there:
 * what plays and where it is, play and pause, 10 s either way, the next one,
 * stop; the rest (tracks, volume) in a panel. On a phone the bar keeps the
 * title and two buttons, and everything is in the panel.
 */

type Send = (c: Command) => void

/** The clock, read twice a second while something moves. */
function useNow(running: boolean) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!running) return
    const id = window.setInterval(() => setNow(Date.now()), 500)
    return () => window.clearInterval(id)
  }, [running])
  return now
}

/** The film's line. The TV jumps once the hand lets go, not all along the way. */
function Timeline({ x, send }: { x: Target; send: Send }) {
  const tb = remoteText().bar
  const now = useNow(!!x.state?.playing)
  const [held, setHeld] = useState<number | null>(null)
  const pressed = useRef(false)
  const rest = useRef(0)
  useEffect(() => () => window.clearTimeout(rest.current), [])
  const of = x.state?.durationMs
  if (!of) return x.state?.screen === 'live' ? <span className={styles.live}>{tb.live}</span> : null
  const at = held ?? positionOf(x, Math.max(now, x.heard))
  const go = (ms: number) => {
    window.clearTimeout(rest.current)
    setHeld(null)
    send({ type: 'seek', position_ms: Math.round(ms) })
  }
  const release = () => {
    if (!pressed.current) return
    pressed.current = false
    if (held !== null) go(held)
  }
  return (
    <div className={styles.timeline}>
      <span className="tabular">{formatClock(at / 1000)}</span>
      <input
        type="range"
        className={styles.range}
        min={0}
        max={of}
        step={1_000}
        value={at}
        aria-label={tb.position}
        aria-valuetext={tb.valueText(formatClock(at / 1000), formatClock(of / 1000))}
        style={{ '--v': at / of } as CSSProperties}
        onChange={(e) => {
          const ms = Number(e.target.value)
          setHeld(ms)
          window.clearTimeout(rest.current)
          if (!pressed.current) rest.current = window.setTimeout(() => go(ms), 500)
        }}
        onKeyDown={(e) => {
          // Ten seconds a key, as the buttons; the jump leaves once the keys rest.
          const dir = e.key === 'ArrowRight' || e.key === 'ArrowUp' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowDown' ? -1 : 0
          if (!dir) return
          e.preventDefault()
          const ms = Math.max(0, Math.min(of, at + dir * 10_000))
          setHeld(ms)
          window.clearTimeout(rest.current)
          rest.current = window.setTimeout(() => go(ms), 500)
        }}
        onPointerDown={() => {
          pressed.current = true
        }}
        onPointerUp={release}
        onPointerCancel={release}
      />
      <span className="tabular">{formatClock(of / 1000)}</span>
    </div>
  )
}

function Transport({ x, send, large }: { x: Target; send: Send; large?: boolean }) {
  const tb = remoteText().bar
  const s = x.state!
  const size = large ? 'lg' : 'sm'
  const tip = large ? 'none' : 'top' // i18n-ignore: tooltip sides
  const icon = large ? 22 : 16
  const seekable = s.durationMs !== undefined
  return (
    <div className={styles.transport} data-large={large || undefined}>
      {seekable && (
        <IconButton size={size} tooltip={tip} label={tb.back10} className={styles.extra} onClick={() => send({ type: 'seek', delta_ms: -10_000 })}>
          <RotateCcw size={icon} aria-hidden="true" />
        </IconButton>
      )}
      <button className={styles.play} aria-label={s.playing ? tb.pause : tb.play} onClick={() => send({ type: s.playing ? 'pause' : 'resume' })}>
        {s.playing ? (
          <Pause size={large ? 26 : 18} fill="currentColor" strokeWidth={0} aria-hidden="true" />
        ) : (
          <Play size={large ? 26 : 18} fill="currentColor" strokeWidth={0} aria-hidden="true" />
        )}
      </button>
      {seekable && (
        <IconButton size={size} tooltip={tip} label={tb.forward10} className={styles.extra} onClick={() => send({ type: 'seek', delta_ms: 10_000 })}>
          <RotateCw size={icon} aria-hidden="true" />
        </IconButton>
      )}
      {s.canNext && (
        <IconButton size={size} tooltip={tip} label={tb.next} className={styles.extra} onClick={() => send({ type: 'next' })}>
          <SkipForward size={icon} fill="currentColor" aria-hidden="true" />
        </IconButton>
      )}
    </div>
  )
}

function Tracks({ name, list, onPick, kind }: { name: string; list: RemoteTrack[]; onPick: (id: string) => void; kind: string }) {
  // The TV answers a moment later: the hand's choice shows until then.
  const [picked, setPicked] = useState<string | null>(null)
  useEffect(() => {
    if (picked === null) return
    const id = window.setTimeout(() => setPicked(null), 3_000)
    return () => window.clearTimeout(id)
  }, [picked])
  if (list.length < 2) return null
  return (
    <fieldset className={styles.tracks}>
      <legend>{name}</legend>
      {list.map((x) => (
        <label key={x.id} className={styles.track}>
          <input type="radio" name={`remote-${kind}`} checked={picked === null ? x.selected : x.id === picked} onChange={() => {
            setPicked(x.id)
            onPick(x.id)
          }} />
          <span>{x.id === 'off' ? remoteText().panel.off : x.label}</span>
        </label>
      ))}
    </fieldset>
  )
}

/** The TV's volume: while the slider is held, one command every 150 ms at most, the last one always. */
function Volume({ x, send }: { x: Target; send: Send }) {
  const tp = remoteText().panel
  const s = x.state!
  const [held, setHeld] = useState<number | null>(null)
  const out = useRef({ at: 0, timer: 0 })
  const slide = (v: number) => {
    const o = out.current
    window.clearTimeout(o.timer)
    const go = () => {
      o.at = Date.now()
      send({ type: 'volume', level: v })
    }
    const wait = o.at + 150 - Date.now()
    if (wait <= 0) go()
    else o.timer = window.setTimeout(go, wait)
  }
  // The TV answers a moment later, rounded to its own steps: the hand's value holds until then.
  useEffect(() => {
    if (held === null) return
    const id = window.setTimeout(() => setHeld(null), 1_200)
    return () => window.clearTimeout(id)
  }, [held])
  if (s.volume === undefined) return null
  const v = held ?? (s.muted ? 0 : s.volume)
  return (
    <section className={styles.block}>
      <h3 className={styles.blockTitle}>{tp.volume}</h3>
      <div className={styles.volume}>
        {/* i18n-ignore: tooltip side */}
        <IconButton size="md" tooltip="none" label={s.muted ? tp.unmute : tp.mute} onClick={() => send({ type: 'volume', step: s.muted ? 'unmute' : 'mute' })}>
          {s.muted ? <VolumeX size={18} aria-hidden="true" /> : <Volume2 size={18} aria-hidden="true" />}
        </IconButton>
        <input
          type="range"
          className={styles.range}
          min={0}
          max={100}
          step={5}
          value={v}
          aria-label={tp.volume}
          aria-valuetext={`${Math.round(v)} %`}
          style={{ '--v': v / 100 } as CSSProperties}
          onChange={(e) => {
            const n = Number(e.target.value)
            setHeld(n)
            slide(n)
          }}
        />
      </div>
      <p className={styles.note}>{tp.volumeNote}</p>
    </section>
  )
}

function Panel({ x, send, other, onClose }: { x: Target; send: Send; other?: string; onClose: () => void }) {
  const tp = remoteText().panel
  const tb = remoteText().bar
  const s = x.state!
  const silent = isSilent(x, useNow(s.playing))
  return (
    <Dialog placement="side" labelledBy="remote-panel" onClose={onClose}>
      <div className={styles.panel}>
        <header className={styles.panelHead}>
          <h2 id="remote-panel" className={styles.panelTitle}>
            {tp.title}
          </h2>
          {/* i18n-ignore: tooltip side */}
          <IconButton label={t.common.close} size="sm" tooltip="none" onClick={onClose}>
            <X size={16} aria-hidden="true" />
          </IconButton>
        </header>
        <div className={styles.panelNow}>
          {s.image && <img src={s.image} alt="" className={styles.panelArt} />}
          <p className={styles.where}>
            <Tv size={14} aria-hidden="true" /> {silent ? tb.silent : tb.on(x.name)}
          </p>
          <p className={styles.panelName}>{s.title ?? tb.untitled}</p>
          {s.subtitle && <p className={styles.panelSub}>{s.subtitle}</p>}
          {other && <p className={styles.note}>{tb.drivenBy(other)}</p>}
        </div>
        <Timeline x={x} send={send} />
        <Transport x={x} send={send} large />
        <Tracks kind="audio" name={tp.audio} list={s.audio} onPick={(id) => send({ type: 'audio', track: id })} />
        <Tracks kind="subtitles" name={tp.subtitles} list={s.subtitles} onPick={(id) => send({ type: 'subtitles', track: id })} />
        <Volume x={x} send={send} />
        <footer className={styles.panelFoot}>
          <Button variant="secondary" icon={<Square size={14} fill="currentColor" strokeWidth={0} />} onClick={() => send({ type: 'stop' })}>
            {tb.stop}
          </Button>
          <Button variant="ghost" onClick={letGo}>
            {tp.letGo}
          </Button>
          <p className={styles.note}>{tp.letGoNote}</p>
        </footer>
      </div>
    </Dialog>
  )
}

export function RemoteBar() {
  const x = useActiveTarget()
  return x ? <Bar key={x.id} x={x} /> : null
}

function Bar({ x }: { x: Target }) {
  const tb = remoteText().bar
  const session = useServerSession()
  const [open, setOpen] = useState(false)
  const s = x.state!
  const silent = isSilent(x, useNow(s.playing))
  // Someone else's hand on the same TV: said, so that a jump nobody here asked for is understood.
  const other = session.state === 'signed_in' ? otherDriver(s.controller, session.me.display_name) : undefined
  const { id, name } = x
  const send = useCallback(
    (c: Command) => {
      void command(id, c).then((p) => {
        if (p) toast(p === 'unreachable' ? remoteText().bar.lost(name) : p === 'silent' ? remoteText().bar.silent : remoteText().bar.notSent)
      })
    },
    [id, name],
  )

  // Android's screen saver is up there: nothing obeys until a key of its own remote is pressed.
  const asleep = s.error === 'screen_saver'
  useEffect(() => {
    if (asleep) toast(`${remoteText().problem.asleep.title}. ${remoteText().problem.asleep.text}`, { ms: 6000 })
  }, [asleep])

  return (
    <div className={styles.bar} role="region" aria-label={tb.label(name)}>
      <button className={styles.now} onClick={() => setOpen(true)} aria-haspopup="dialog" aria-label={`${s.title ?? tb.untitled}. ${tb.more}`}>
        <span className={styles.art} aria-hidden="true">
          {s.image ? <img src={s.image} alt="" /> : <Tv size={20} strokeWidth={1.7} />}
        </span>
        <span className={styles.nowText}>
          <span className={styles.name}>{[s.title ?? tb.untitled, s.subtitle].filter(Boolean).join(' · ')}</span>
          <span className={styles.where}>
            <Tv size={12} aria-hidden="true" />
            <span className={styles.whereText}>{silent ? tb.silent : [tb.on(name), other && tb.drivenBy(other)].filter(Boolean).join(' · ')}</span>
          </span>
        </span>
      </button>
      <div className={styles.center}>
        <Transport x={x} send={send} />
        <Timeline x={x} send={send} />
      </div>
      <div className={styles.side}>
        {/* i18n-ignore: tooltip side */}
        <IconButton size="sm" tooltip="top" label={tb.more} aria-haspopup="dialog" className={styles.more} onClick={() => setOpen(true)}>
          <Captions size={16} aria-hidden="true" />
        </IconButton>
        {/* i18n-ignore: tooltip side */}
        <IconButton size="sm" tooltip="top" label={tb.stop} onClick={() => send({ type: 'stop' })}>
          <Square size={13} fill="currentColor" strokeWidth={0} aria-hidden="true" />
        </IconButton>
      </div>
      {open && <Panel x={x} send={send} other={other} onClose={() => setOpen(false)} />}
    </div>
  )
}
