import { X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Dialog } from '../../design/primitives/Dialog'
import { IconButton } from '../../design/primitives/IconButton'
import { usePlayer, usePlayerPosition } from '../../lib/player'
import { fetchLyrics, fetchYouTubeLyrics, lineAt } from '../../lib/lyrics'
import type { Lyrics } from '../../lib/lyrics'
import { t as dict } from '../../i18n'
import styles from './LyricsPanel.module.css'

/*
 * The words of the song playing (lot 6, ADR 0057), from a .lrc or .txt the
 * server finds beside it. Timed words follow the song: the line sung stands
 * out and stays in view; a line pressed takes the song there.
 */
export function LyricsPanel({ onClose }: { onClose: () => void }) {
  const p = usePlayer()
  const tl = dict.player.lyrics
  const track = p.album?.tracks[p.index]
  // A library track by its id; a passing song of YouTube by its video.
  const trackId = track?.id ?? (track?.videoId ? `yt:${track.videoId}` : undefined)
  const [got, setGot] = useState<{ id: string; lyrics?: Lyrics; failed?: boolean } | null>(null)
  useEffect(() => {
    if (!trackId) return
    const run = { on: true }
    const ask = trackId.startsWith('yt:') ? fetchYouTubeLyrics(trackId.slice(3)) : fetchLyrics(trackId) // i18n-ignore: key prefix
    ask.then(
      (lyrics) => run.on && setGot({ id: trackId, lyrics }),
      () => run.on && setGot({ id: trackId, failed: true }),
    )
    return () => {
      run.on = false
    }
  }, [trackId])
  const mine = got && got.id === trackId ? got : null

  return (
    <Dialog labelledBy="lyrics-title" placement="side" onClose={onClose}>
      <div className={styles.panel}>
        <header className={styles.head}>
          <div>
            <h2 id="lyrics-title" className={styles.h}>
              {tl.title}
            </h2>
            {track && <p className={styles.song}>{[track.title, track.artist ?? p.album?.artist].filter(Boolean).join(' · ')}</p>}
          </div>
          {/* i18n-ignore: tooltip side */}
          <IconButton size="sm" label={tl.close} tooltip="none" onClick={onClose}>
            <X size={16} aria-hidden="true" />
          </IconButton>
        </header>
        {!trackId ? (
          <p className={styles.empty}>{tl.notHere}</p>
        ) : !mine ? (
          <p className={styles.empty}>{tl.loading}</p>
        ) : mine.failed ? (
          <p className={styles.empty}>{tl.failed}</p>
        ) : !mine.lyrics ? (
          <p className={styles.empty}>{tl.none}</p>
        ) : mine.lyrics.synced ? (
          <Synced lyrics={mine.lyrics} />
        ) : (
          <div className={styles.plain}>
            {mine.lyrics.lines.map((l, i) => (
              <p key={i} className={styles.line}>
                {l.text || ' '}
              </p>
            ))}
            {mine.lyrics.source === 'youtube' && <p className={styles.by}>{tl.fromYouTube(mine.lyrics.by)}</p>}
          </div>
        )}
      </div>
    </Dialog>
  )
}

function Synced({ lyrics }: { lyrics: Lyrics }) {
  const p = usePlayer()
  const at = lineAt(lyrics.lines, usePlayerPosition() * 1000)
  const box = useRef<HTMLOListElement>(null)
  useEffect(() => {
    const el = box.current?.querySelector<HTMLElement>('[data-now]')
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches // i18n-ignore: media query
    el?.scrollIntoView({ block: 'center', behavior: reduce ? 'auto' : 'smooth' })
  }, [at])
  return (
    <ol ref={box} className={styles.synced}>
      {lyrics.lines.map((l, i) => (
        <li key={i}>
          <button type="button" className={styles.timed} data-now={i === at || undefined} data-past={i < at || undefined} aria-current={i === at || undefined} onClick={() => p.seek((l.at_ms ?? 0) / 1000)}>
            {l.text || '♪'}
          </button>
        </li>
      ))}
    </ol>
  )
}
