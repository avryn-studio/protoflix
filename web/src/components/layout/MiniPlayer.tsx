import { Heart, Infinity as Autoplay, ListMusic, MicVocal, Moon, Pause, Play, Repeat, Repeat1, Shuffle, SkipBack, SkipForward, ThumbsDown, Volume1, Volume2, VolumeX, X } from 'lucide-react'
import type { CSSProperties, PointerEvent } from 'react'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { fmtTrack } from '../../lib/musicFormat'
import { usePlayer, usePlayerPosition } from '../../lib/player'
import { AlbumCover } from '../AlbumCover'
import { IconButton } from '../../design/primitives/IconButton'
import styles from './MiniPlayer.module.css'
import { t as dict } from '../../i18n'

// The queue and the lyrics open on demand: out of the first load.
const QueuePanel = lazy(() => import('./QueuePanel').then((m) => ({ default: m.QueuePanel })))
const LyricsPanel = lazy(() => import('./LyricsPanel').then((m) => ({ default: m.LyricsPanel })))

/** A slider driven by pointer drag, so seeking and volume feel direct. */
function Scrub({
  value,
  onChange,
  label,
  valueText,
  className,
}: {
  value: number
  onChange: (v: number) => void
  label: string
  valueText: string
  className?: string
}) {
  const el = useRef<HTMLDivElement>(null)
  const at = (e: PointerEvent) => {
    const r = el.current!.getBoundingClientRect()
    return Math.max(0, Math.min(1, (e.clientX - r.left) / r.width))
  }
  return (
    <div
      ref={el}
      className={`${styles.scrub} ${className ?? ''}`}
      role="slider"
      tabIndex={0}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(value * 100)}
      aria-valuetext={valueText}
      style={{ '--v': value } as CSSProperties}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId)
        onChange(at(e))
      }}
      onPointerMove={(e) => e.currentTarget.hasPointerCapture(e.pointerId) && onChange(at(e))}
      onKeyDown={(e) => {
        if (e.key === 'ArrowRight') onChange(Math.min(1, value + 0.05))
        if (e.key === 'ArrowLeft') onChange(Math.max(0, value - 0.05))
      }}
    >
      <span className={styles.scrubTrack}>
        <span className={styles.scrubFill} />
      </span>
      <span className={styles.scrubThumb} />
    </div>
  )
}

/** The clock and the bar: the only part that follows the position, four times a second. */
function Timeline({ duration, seek }: { duration: number; seek: (s: number) => void }) {
  const position = usePlayerPosition()
  const tm = dict.player.mini
  return (
    <div className={styles.timeline}>
      <span className="tabular">{fmtTrack(position)}</span>
      <Scrub
        className={styles.seek}
        label={tm.position}
        value={position / duration}
        valueText={tm.valueText(fmtTrack(position), fmtTrack(duration))}
        onChange={(v) => seek(v * duration)}
      />
      <span className="tabular">{fmtTrack(duration)}</span>
    </div>
  )
}

/**
 * Floating player at the bottom of every page once music starts. It sits
 * on the same ground as the rail's bubbles and takes the cover's colour.
 */
/** The steps of the sleep timer, one press each (lot 5): off, minutes, then the end of the song. */
const SLEEP_STEPS: (number | 'song' | null)[] = [15, 30, 60, 'song', null]

/** The sleep timer: each press goes to the next step; what is left shows beside it. */
function SleepButton() {
  const p = usePlayer()
  const ts = dict.player.sleep
  const s = p.sleep
  // The minutes left, drawn again every 20 s while the timer runs.
  const [now, setNow] = useState(() => Date.now())
  const at = s && 'at' in s ? s.at : 0
  useEffect(() => {
    if (!at) return
    const tick = () => setNow(Date.now())
    const first = window.setTimeout(tick, 0)
    const id = window.setInterval(tick, 20_000)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(id)
    }
  }, [at])
  // Never more than the timer was set to, before the first tick.
  const left = at ? Math.max(1, Math.min(Math.ceil((at - now) / 60_000), 60)) : 0
  const step = !s ? -1 : 'song' in s ? SLEEP_STEPS.indexOf('song') : SLEEP_STEPS.findIndex((x) => typeof x === 'number' && x >= left)
  const nextStep = SLEEP_STEPS[(step + 1) % SLEEP_STEPS.length]
  const label = !s ? ts.off : 'song' in s ? ts.endOfSong : ts.left(left)
  return (
    <>
      {/* i18n-ignore: tooltip side */}
      <IconButton size="sm" label={`${label}. ${ts.next(nextStep)}`} tooltip="top" aria-pressed={!!s} data-on={s ? true : undefined} className={styles.mode} onClick={() => p.setSleep(nextStep)}>
        <Moon size={15} aria-hidden="true" />
      </IconButton>
      {s && (
        <span className={styles.sleepLeft} aria-hidden="true">
          {'song' in s ? ts.endShort : ts.leftShort(left)}
        </span>
      )}
    </>
  )
}

export function MiniPlayer() {
  const p = usePlayer()
  const [showQueue, setShowQueue] = useState(false)
  const [showLyrics, setShowLyrics] = useState(false)
  if (!p.album) return null
  const track = p.album.tracks[p.index]
  const VolIcon = p.volume === 0 ? VolumeX : p.volume < 0.5 ? Volume1 : Volume2
  const tm = dict.player.mini
  // The server's queue (ADR 0057): its settings, and what to do with the song playing.
  const q = p.queue
  const cur = q?.current
  const repeat = q?.settings.repeat ?? 'off'
  const RepeatIcon = repeat === 'one' ? Repeat1 : Repeat
  const nextRepeat = repeat === 'off' ? 'all' : repeat === 'all' ? 'one' : 'off'

  return (
    <div
      className={styles.player}
      role="region"
      aria-label={tm.label}
      style={{ '--cover': p.album.palette[2] } as CSSProperties}
    >
      <Link to={p.album.href ?? `/musique/album/${p.album.id}`} viewTransition className={styles.now}>
        <span className={styles.cover} data-playing={p.playing || undefined}>
          {/* A playlist's track shows its own album's cover. */}
          <AlbumCover key={track.cover ?? p.album.id} album={track.cover ? { ...p.album, cover: track.cover } : p.album} bare className={styles.coverArt} />
        </span>
        <span className={styles.nowText}>
          <span className={styles.track} key={track.n}>
            {track.title}
          </span>
          <span className={styles.artist}>
            {track.album ? `${track.artist} · ${track.album}` : `${p.album.artist} · ${p.album.title}`}
          </span>
          {track.reason && <span className={styles.reason}>{track.reason}</span>}
        </span>
      </Link>

      <div className={styles.center}>
        <div className={styles.controls}>
          {q && (
            // i18n-ignore: tooltip side
            <IconButton size="sm" label={tm.shuffle} tooltip="top" aria-pressed={q.settings.shuffle} data-on={q.settings.shuffle || undefined} className={styles.mode} onClick={() => p.setQueue({ shuffle: !q.settings.shuffle })}>
              <Shuffle size={15} aria-hidden="true" />
            </IconButton>
          )}
          {/* i18n-ignore: tooltip side */}
          <IconButton size="sm" label={dict.common.previous} tooltip="top" onClick={p.prev}>
            <SkipBack size={16} fill="currentColor" strokeWidth={0} aria-hidden="true" />
          </IconButton>
          <button className={styles.playBtn} aria-label={p.playing ? tm.pause : tm.play} onClick={p.toggle}>
            {p.playing ? (
              <Pause size={18} fill="currentColor" strokeWidth={0} aria-hidden="true" />
            ) : (
              <Play size={18} fill="currentColor" strokeWidth={0} aria-hidden="true" style={{ marginLeft: 2 }} />
            )}
          </button>
          {/* i18n-ignore: tooltip side */}
          <IconButton size="sm" label={dict.common.next} tooltip="top" onClick={p.next}>
            <SkipForward size={16} fill="currentColor" strokeWidth={0} aria-hidden="true" />
          </IconButton>
          {q && (
            // i18n-ignore: tooltip side
            <IconButton size="sm" label={tm.repeat[repeat]} tooltip="top" aria-pressed={repeat !== 'off'} data-on={repeat !== 'off' || undefined} className={styles.mode} onClick={() => p.setQueue({ repeat: nextRepeat })}>
              <RepeatIcon size={15} aria-hidden="true" />
            </IconButton>
          )}
        </div>
        <Timeline duration={track.duration} seek={p.seek} />
      </div>

      <div className={styles.side}>
        {q && cur && (
          <>
            {/* i18n-ignore: tooltip side */}
            <IconButton size="sm" label={cur.liked ? tm.unlike : tm.like} tooltip="top" aria-pressed={cur.liked} data-on={cur.liked || undefined} className={styles.mode} onClick={p.like}>
              <Heart size={15} fill={cur.liked ? 'currentColor' : 'none'} aria-hidden="true" />
            </IconButton>
            {/* i18n-ignore: tooltip side */}
            <IconButton size="sm" label={tm.notThis} tooltip="top" onClick={p.notThis}>
              <ThumbsDown size={15} aria-hidden="true" />
            </IconButton>
            {/* i18n-ignore: tooltip side */}
            <IconButton size="sm" label={tm.autoplay} tooltip="top" aria-pressed={q.settings.autoplay} data-on={q.settings.autoplay || undefined} className={styles.mode} onClick={() => p.setQueue({ autoplay: !q.settings.autoplay })}>
              <Autoplay size={15} aria-hidden="true" />
            </IconButton>
            {/* i18n-ignore: tooltip side */}
            <IconButton size="sm" label={dict.player.queue.open} tooltip="top" aria-haspopup="dialog" onClick={() => setShowQueue(true)}>
              <ListMusic size={15} aria-hidden="true" />
            </IconButton>
          </>
        )}
        {p.album.server && <SleepButton />}
        {p.album.tracks[p.index]?.id && (
          // i18n-ignore: tooltip side
          <IconButton size="sm" label={dict.player.lyrics.open} tooltip="top" aria-haspopup="dialog" onClick={() => setShowLyrics(true)}>
            <MicVocal size={15} aria-hidden="true" />
          </IconButton>
        )}
        {showLyrics && (
          <Suspense fallback={null}>
            <LyricsPanel onClose={() => setShowLyrics(false)} />
          </Suspense>
        )}
        {showQueue && (
          <Suspense fallback={null}>
            <QueuePanel onClose={() => setShowQueue(false)} />
          </Suspense>
        )}
        {/* i18n-ignore: format names */}
        <span className={styles.format}>{p.album.hiRes ? 'Hi-Res' : p.album.server ? p.album.format.split(' · ')[0] : 'CD'}</span>
        <VolIcon size={17} className={styles.volIcon} aria-hidden="true" />
        <Scrub
          className={styles.volume}
          label={tm.volume}
          value={p.volume}
          valueText={tm.volumeText(Math.round(p.volume * 100))}
          onChange={p.setVolume}
        />
        {/* i18n-ignore: tooltip side */}
        <IconButton size="sm" label={tm.close} tooltip="top" onClick={p.close}>
          <X size={16} aria-hidden="true" />
        </IconButton>
      </div>
    </div>
  )
}
