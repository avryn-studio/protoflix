import { Pause, Play, SkipBack, SkipForward, Volume1, Volume2, VolumeX, X } from 'lucide-react'
import type { CSSProperties, PointerEvent } from 'react'
import { useRef } from 'react'
import { Link } from 'react-router-dom'
import { fmtTrack } from '../../lib/musicFormat'
import { usePlayer, usePlayerPosition } from '../../lib/player'
import { AlbumCover } from '../AlbumCover'
import { IconButton } from '../../design/primitives/IconButton'
import styles from './MiniPlayer.module.css'
import { t as dict } from '../../i18n'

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
export function MiniPlayer() {
  const p = usePlayer()
  if (!p.album) return null
  const track = p.album.tracks[p.index]
  const VolIcon = p.volume === 0 ? VolumeX : p.volume < 0.5 ? Volume1 : Volume2
  const tm = dict.player.mini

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
        </span>
      </Link>

      <div className={styles.center}>
        <div className={styles.controls}>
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
        </div>
        <Timeline duration={track.duration} seek={p.seek} />
      </div>

      <div className={styles.side}>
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
