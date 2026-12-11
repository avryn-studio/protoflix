import { Check } from 'lucide-react'
import { AlbumCover } from '../../components/AlbumCover'
import { Blank } from '../../components/Blank'
import { Photo } from '../../components/Photo'
import { albumById } from '../../data/music'
import { t } from '../../i18n'
import styles from './Downloads.module.css'
import { sourceName } from './identify'
import type { Identified } from './identify'
import { artFor } from './model'

/* The pictures and marks of a download: its recognised content, its curve, its pieces. */

/** The recognised content's image: the work its file became or the one its name named (server paths), else the demo's, or a plain ground while unknown. */
export function MediaArt({ id, media, image, sizes, className }: { id: string; media: Identified; image?: string; sizes: string; className: string }) {
  if (image) return <Photo name={image} kind="backdrop" sizes={sizes} fallback={artFor(id)} focusY={0.3} className={className} />
  const art = media.match?.art
  if (art && 'album' in art) {
    const album = albumById(art.album)
    if (album) return <AlbumCover album={album} className={className} />
  }
  if (art && 'name' in art) return <Photo name={art.name} kind={art.kind} sizes={sizes} fallback={artFor(id)} focusY={0.25} className={className} />
  // Not recognised yet: a plain ground, never a drawn scene that would pass for a film.
  return <Blank className={className} />
}

/** Recognition summary under the title: parsed tags and what it is. */
export function Recognition({ media }: { media: Identified }) {
  const r = t.downloads.recognition
  const tags = [media.parsed.resolution, ...media.parsed.tags].filter(Boolean) as string[]
  return (
    <span className={styles.recog}>
      {media.match ? (
        <span className={styles.recogBadge} data-kind={media.match.inLibrary ? 'library' : 'found'}>
          <Check size={11} strokeWidth={3} aria-hidden="true" />
          {media.match.inLibrary
            ? media.match.kind === 'music'
              ? r.inLibrary
              : media.parsed.season !== undefined
                ? r.newEpisode
                : r.newVersion
            : r.recognised}{' '}
          · {r.kinds[media.match.kind]}
          {media.match.year > 0 && ` ${media.match.year}`} · {sourceName(media.match.source)}
          {!media.server && ` · ${Math.round(media.confidence * 100)} %`}
        </span>
      ) : (
        <span className={styles.recogBadge} data-kind="unknown">
          {r.unrecognised(r.kinds[media.parsed.kind])}
        </span>
      )}
      {tags.slice(0, 5).map((tag) => (
        <span key={tag} className={styles.tag}>
          {tag}
        </span>
      ))}
    </span>
  )
}

/** Smooth area curve for a list of values, in a 100 × h box. */
function areaPath(values: number[], h: number, max: number) {
  if (values.length < 2) return { line: '', area: '' }
  const pts = values.map((v, i) => [(i / (values.length - 1)) * 100, h - (v / max) * (h - 4) - 2])
  let line = `M${pts[0][0]},${pts[0][1]}`
  for (let i = 1; i < pts.length; i++) {
    const [x0, y0] = pts[i - 1]
    const [x1, y1] = pts[i]
    const cx = (x0 + x1) / 2
    line += ` C${cx},${y0} ${cx},${y1} ${x1},${y1}`
  }
  return { line, area: `${line} L100,${h} L0,${h} Z` }
}

export function Curve({ values, height, className }: { values: number[]; height: number; className?: string }) {
  const max = Math.max(1, ...values) * 1.15
  const { line, area } = areaPath(values, height, max)
  return (
    <svg viewBox={`0 0 100 ${height}`} preserveAspectRatio="none" className={className} aria-hidden="true">
      <path d={area} className={styles.curveArea} />
      <path d={line} className={styles.curveLine} vectorEffect="non-scaling-stroke" />
    </svg>
  )
}

/** Torrent piece map: pieces arrive out of order, so received ones are scattered. */
export function Pieces({ id, progress }: { id: string; progress: number }) {
  const n = 96
  let h = 0
  for (const c of id) h = (h * 31 + c.charCodeAt(0)) >>> 0
  return (
    <span className={styles.pieces} aria-hidden="true">
      {Array.from({ length: n }, (_, i) => {
        const r = (((i + 1) * 2654435761 + h) >>> 0) / 4294967296
        return <span key={i} data-on={r < progress || undefined} />
      })}
    </span>
  )
}
