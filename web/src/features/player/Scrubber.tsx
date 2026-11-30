import { useRef, useState } from 'react'
import type { CSSProperties, PointerEvent } from 'react'
import { Photo } from '../../components/Photo'
import type { TitleDetail } from '../../data/titles'
import { chapterAt, fmtTime } from './playback'
import type { Chapter } from './playback'
import { previewFrame } from '../../lib/library'
import type { ApiPreviews } from '../../lib/library'
import { sheetsAround, spriteStyle, useSheet } from './seekPreview'
import styles from './Player.module.css'
import { t as dict } from '../../i18n'

const clamp01 = (x: number) => Math.max(0, Math.min(1, x))

/**
 * Timeline cut into chapters, YouTube-style: each segment fills on its
 * own, the hovered one swells, and the preview names it.
 */
export function Scrubber({
  t,
  position,
  duration,
  chapters,
  focusX,
  available,
  buffered,
  preview = 'frames',
  previews,
  pending,
  onSeek,
}: {
  t: TitleDetail
  position: number
  duration: number
  /** In order, end to end; empty: one span, no chapter named. */
  chapters: Chapter[]
  focusX?: number
  /** Still downloading: share of the file already received; the rest can't be reached. */
  available?: number
  /** What the browser really holds, in seconds (a real file); drawn up to there. */
  buffered?: number
  /**
   * 'frames': a picture under the cursor (the demo's stills). 'time': the
   * time and the chapter only, as long as the server makes no thumbnails:
   * no picture is passed off as the moment's.
   */
  preview?: 'frames' | 'time'
  /** With 'time': the server's seek-bar images, shown once their sheet is loaded (the time alone until then). */
  previews?: ApiPreviews | null
  /** A jump the server is preparing: where it goes. */
  pending?: number | null
  onSeek: (s: number) => void
}) {
  const el = useRef<HTMLDivElement>(null)
  const [hover, setHover] = useState<number | null>(null)
  const [drag, setDrag] = useState(false)
  // Null on a bar with no width (a hidden page): no place to go.
  const at = (e: PointerEvent): number | null => {
    const r = el.current!.getBoundingClientRect()
    return r.width > 0 ? clamp01((e.clientX - r.left) / r.width) : null
  }
  const hoverS = hover === null ? null : hover * duration
  const hoverChapter = hoverS === null ? undefined : chapterAt(chapters, hoverS)
  // No chapters: the whole film as one span, nothing named.
  const spans = chapters.length ? chapters : [{ start: 0, end: duration, name: '' }]
  const hoverSpan = hoverS === null ? undefined : chapterAt(spans, hoverS)
  const sprites = preview === 'time' && previews?.frames && previews.sheets.length ? previews : null
  const around = sprites && hoverS !== null ? sheetsAround(sprites, hoverS * 1000) : undefined
  const sheet = useSheet(around?.sheet, around?.neighbour)
  const frame = sprites && sheet && hoverS !== null ? previewFrame(sprites, hoverS * 1000) : null

  return (
    <div
      ref={el}
      className={styles.scrub}
      data-drag={drag || undefined}
      role="slider"
      tabIndex={0}
      aria-label={dict.player.scrubber.position}
      aria-valuemin={0}
      aria-valuemax={Math.round(duration)}
      aria-valuenow={Math.round(position)}
      aria-valuetext={dict.player.scrubber.valueText(fmtTime(position), fmtTime(duration))}
      style={{ '--v': position / duration, '--h': hover ?? 0 } as CSSProperties}
      onPointerDown={(e) => {
        e.currentTarget.setPointerCapture(e.pointerId)
        setDrag(true)
        const x = at(e)
        if (x !== null) onSeek(x * duration)
      }}
      onPointerMove={(e) => {
        const x = at(e)
        setHover(x)
        if (x !== null && e.currentTarget.hasPointerCapture(e.pointerId)) onSeek(x * duration)
      }}
      onPointerUp={() => setDrag(false)}
      onPointerLeave={() => !drag && setHover(null)}
      onKeyDown={(e) => {
        // The slider pattern: arrows move 10 s, Page keys a minute, Home and End to the ends.
        const by: Record<string, number> = { ArrowLeft: -10, ArrowDown: -10, ArrowRight: 10, ArrowUp: 10, PageDown: -60, PageUp: 60 }
        let to: number | null = null
        if (e.key in by) to = position + by[e.key]
        else if (e.key === 'Home') to = 0
        else if (e.key === 'End') to = duration - 1
        if (to === null) return
        e.preventDefault()
        onSeek(Math.max(0, Math.min(duration - 1, to)))
      }}
    >
      <span className={styles.segments}>
        {spans.map((c) => {
          const w = (c.end - c.start) / duration
          return (
            <span
              key={c.start}
              className={styles.segment}
              data-hover={hoverSpan === c || undefined}
              style={{ flexGrow: w } as CSSProperties}
            >
              <span
                className={styles.segBuffer}
                data-download={available ? '' : undefined}
                style={{ transform: `scaleX(${clamp01(((available !== undefined ? available * duration : (buffered ?? position + 240)) - c.start) / (c.end - c.start))})` }}
              />
              {hoverS !== null && <span className={styles.segHover} style={{ transform: `scaleX(${clamp01((hoverS - c.start) / (c.end - c.start))})` }} />}
              <span className={styles.segPlayed} style={{ transform: `scaleX(${clamp01((position - c.start) / (c.end - c.start))})` }} />
            </span>
          )
        })}
      </span>
      <span className={styles.knob} />

      {pending != null && (
        <span className={styles.pending} style={{ '--p': clamp01(pending / duration) } as CSSProperties} role="status">
          <span className={styles.pendingSpin} aria-hidden="true" />
          <span>{dict.player.scrubber.seekingTo(fmtTime(pending))}</span>
        </span>
      )}

      {hover !== null && preview === 'time' && !frame && (
        <span className={styles.preview} data-time-only aria-hidden="true">
          <span className={styles.previewClock}>{fmtTime(hoverS!)}</span>
          {hoverChapter && <span className={styles.previewChapter}>{hoverChapter.name}</span>}
        </span>
      )}

      {hover !== null && frame && sheet && (
        <span className={styles.preview} data-sprite aria-hidden="true">
          <span
            className={styles.previewFrame}
            data-sprite
            style={{ '--ar': frame.width / frame.height, ...spriteStyle(frame, sheet.width, sheet.height) } as CSSProperties}
          />
          <span className={styles.previewClock}>{fmtTime(hoverS!)}</span>
          {hoverChapter && <span className={styles.previewChapter}>{hoverChapter.name}</span>}
        </span>
      )}

      {hover !== null && preview === 'frames' && (
        <span className={styles.preview} aria-hidden="true">
          <span className={styles.previewFrame}>
            <Photo
              name={t.backdrop ?? t.poster}
              kind={t.backdrop ? (t.backdropKind ?? 'backdrop') : 'poster'}
              sizes="260px"
              fallback={t.artwork}
              focusX={clamp01((focusX ?? 0.5) * 0.4 + hover * 0.6)}
              focusY={0.3}
              className={styles.previewArt}
            />
            <span className={styles.previewTime}>{fmtTime(hoverS!)}</span>
          </span>
          {hoverChapter && <span className={styles.previewChapter}>{hoverChapter.name}</span>}
        </span>
      )}
    </div>
  )
}
