import { Camera, ChevronLeft, ChevronRight, Download, MapPin, Trash2, X } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import type { CSSProperties } from 'react'
import { Dialog } from '../../design/primitives/Dialog'
import { IconButton } from '../../design/primitives/IconButton'
import { formatBytes, formatDate, formatNumber, formatTime, t } from '../../i18n'
import { byMonth, coords, ratioOf, whenOf } from './photoFacts'
import styles from './Photos.module.css'
import type { PrivatePhoto } from './uploads'

/*
 * The photos of « Ma bibliothèque »: by month, in rows that keep each
 * picture's shape, then one at a time in a viewer. Thumbnails come upright
 * and stripped from the server; the original, with its metadata, is only a
 * download. Where a photo was taken is read from its file and shown here
 * to its owner alone: no map service is asked.
 */

const thumb = (p: PrivatePhoto, width: 320 | 1280) => `${p.thumbnail_url}?width=${width}`

export function PhotoGrid({ photos, onRemove }: { photos: PrivatePhoto[]; onRemove: (p: PrivatePhoto) => void }) {
  const months = useMemo(() => byMonth(photos), [photos])
  const ordered = useMemo(() => months.flatMap((m) => m.photos), [months])
  const [open, setOpen] = useState<string | null>(null)
  const tm = t.catalog.myLibrary
  const index = open ? ordered.findIndex((p) => p.id === open) : -1

  return (
    <>
      {months.map((m, g) => (
        <section key={m.key} className={styles.month} aria-labelledby={`photos-${m.key}`}>
          <h2 id={`photos-${m.key}`} className={styles.monthTitle}>
            {m.label}
            <span className="tabular">{m.photos.length}</span>
          </h2>
          <ul className={styles.rows}>
            {m.photos.map((p, i) => (
              <li key={p.id} className={styles.tile} style={{ '--r': ratioOf(p), '--i': g === 0 ? Math.min(i, 16) : 0 } as CSSProperties}>
                <button className={styles.tileButton} onClick={() => setOpen(p.id)} aria-label={tm.photoOpen(p.name)}>
                  <img src={thumb(p, 320)} alt="" loading="lazy" decoding="async" width={320} height={Math.round(320 / ratioOf(p))} />
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
      {index >= 0 && (
        <Viewer
          photos={ordered}
          index={index}
          onMove={(i) => setOpen(ordered[i].id)}
          onClose={() => setOpen(null)}
          onRemove={(p) => {
            setOpen(null)
            onRemove(p)
          }}
        />
      )}
    </>
  )
}

function Viewer({ photos, index, onMove, onClose, onRemove }: { photos: PrivatePhoto[]; index: number; onMove: (i: number) => void; onClose: () => void; onRemove: (p: PrivatePhoto) => void }) {
  const p = photos[index]
  const tv = t.catalog.myLibrary.viewer
  const tm = t.catalog.myLibrary
  const prev = index > 0 ? index - 1 : -1
  const next = index < photos.length - 1 ? index + 1 : -1

  // Arrows go through the photos; Escape is the dialog's own.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' && prev >= 0) onMove(prev)
      if (e.key === 'ArrowRight' && next >= 0) onMove(next)
    }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [prev, next, onMove])

  // The neighbours are fetched ahead: moving on shows at once.
  useEffect(() => {
    for (const i of [prev, next]) if (i >= 0) new Image().src = thumb(photos[i], 1280)
  }, [prev, next, photos])

  const when = whenOf(p)
  const facts: [string, string][] = [
    [p.taken_at ? tv.taken : tv.added, `${formatDate(when)} · ${formatTime(when)}`],
    ...(p.camera ? [[tv.camera, p.camera] as [string, string]] : []),
    [tv.size, `${formatNumber(p.width)} × ${formatNumber(p.height)} · ${formatBytes(p.size_bytes)}`],
  ]

  return (
    <Dialog label={tv.label(p.name)} onClose={onClose} size="wide" className={styles.viewer}>
      <div className={styles.stage}>
        <img key={p.id} className={styles.picture} src={thumb(p, 1280)} alt={p.name} />
        {prev >= 0 && (
          <button className={`${styles.nav} ${styles.navPrev}`} onClick={() => onMove(prev)} aria-label={tm.previous}>
            <ChevronLeft size={26} />
          </button>
        )}
        {next >= 0 && (
          <button className={`${styles.nav} ${styles.navNext}`} onClick={() => onMove(next)} aria-label={tm.next}>
            <ChevronRight size={26} />
          </button>
        )}
        <span className={`${styles.position} tabular`} aria-live="polite">
          {tv.position(index + 1, photos.length)}
        </span>
      </div>
      <aside className={styles.info} aria-label={tv.info}>
        <header className={styles.infoHead}>
          <h2>{p.name}</h2>
          <IconButton label={tv.close} onClick={onClose}>
            <X size={18} aria-hidden="true" />
          </IconButton>
        </header>
        <dl className={styles.facts}>
          {facts.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{k === tv.camera ? <Camera size={14} aria-hidden="true" /> : null}{v}</dd>
            </div>
          ))}
          {p.location && (
            <div>
              <dt>{tv.place}</dt>
              <dd>
                <MapPin size={14} aria-hidden="true" />
                <span className="tabular">{coords(p.location.latitude, p.location.longitude)}</span>
              </dd>
              <dd className={styles.note}>{tv.placeNote}</dd>
            </div>
          )}
        </dl>
        <footer className={styles.actions}>
          <a className={styles.action} href={p.url} download={p.name}>
            <Download size={16} aria-hidden="true" /> {tv.download}
          </a>
          <button className={`${styles.action} ${styles.danger}`} onClick={() => onRemove(p)}>
            <Trash2 size={16} aria-hidden="true" /> {tm.removeLabel(p.name)}
          </button>
        </footer>
      </aside>
    </Dialog>
  )
}
