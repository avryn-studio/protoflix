import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import type { ArtworkSpec } from '../data/types'
import { DEMO } from '../lib/demo'
import { mediaSrc } from '../lib/media'
import type { MediaKind } from '../lib/media'
import { Artwork } from './Artwork'
import { Blank } from './Blank'
import styles from './Photo.module.css'

type Props = {
  name?: string
  kind: MediaKind
  /** Rendered width hint for srcset selection, e.g. "75vw". */
  sizes: string
  /** Shown while loading and kept if the image fails. */
  fallback: ArtworkSpec
  className?: string
  focusX?: number
  /** Vertical focal point, 0 (top) to 1 (bottom). Default: centre. */
  focusY?: number
  eager?: boolean
  /** Fallback scene animation (hero only). */
  alive?: boolean
  /** The image's dominant colour (from the server): the ground it arrives on. */
  tint?: string
  /**
   * What stands in when there is no image at all: a plain ground with the
   * kind's mark (a title), or the ground alone in `tint` (a person: their
   * initials go on top). The demo keeps its drawn scenes.
   */
  absent?: 'mark' | 'veil'
}

/**
 * Artwork image with a graceful arrival. While a real picture loads, a ground
 * in its own dominant colour holds the space, crossed by a slow sweep; the
 * photo then resolves out of a soft blur once decoded. With no picture at
 * all, the ground stays, plain: never a drawn scene that would pass for the
 * film (only the demo, which has no real pictures for everything, draws one).
 */
export function Photo({ name, kind, sizes, fallback, className, focusX = 0.5, focusY = 0.5, eager, alive, tint, absent = 'mark' }: Props) {
  // settled: the photo is fully in; the fallback scene is gone from the DOM.
  const [state, setState] = useState<'loading' | 'loaded' | 'settled' | 'error'>('loading')
  // A bare name is a demo picture (public/media): only the demo has them.
  const src = name && (DEMO || name.startsWith('/') || name.startsWith('http')) ? mediaSrc(name, kind) : null
  // Settled even when the fade's end is never reported (a hidden tab, an interrupted transition).
  useEffect(() => {
    if (state !== 'loaded') return
    const id = window.setTimeout(() => setState('settled'), 1400)
    return () => window.clearTimeout(id)
  }, [state])

  return (
    <div className={`${styles.wrap} ${className ?? ''}`} data-state={src ? state : 'error'}>
      {/* Underneath while the photo fades in, then removed: dozens of SVG scenes cost paint and memory. */}
      {state !== 'settled' &&
        (src && state !== 'error' ? (
          <Blank tint={tint} loading className={styles.veil} />
        ) : DEMO && absent === 'mark' ? (
          <Artwork spec={fallback} className={styles.fallback} alive={alive && state === 'loading'} />
        ) : (
          <Blank tint={tint} icon={absent === 'veil' ? null : undefined} />
        ))}
      {src && state !== 'error' && (
        <img
          className={styles.img}
          src={src.src}
          srcSet={src.srcSet}
          sizes={sizes}
          alt=""
          decoding="async"
          loading={eager ? 'eager' : 'lazy'}
          fetchPriority={eager ? 'high' : undefined}
          draggable={false}
          // Already in cache (revisit, slide change): show it at once, no blur-in.
          ref={(el) => {
            if (el?.complete && el.naturalWidth) el.dataset.instant = ''
          }}
          style={{ objectPosition: `${focusX * 100}% ${focusY * 100}%` } as CSSProperties}
          onLoad={(e) => setState(e.currentTarget.dataset.instant !== undefined ? 'settled' : 'loaded')}
          onTransitionEnd={(e) => {
            if (e.propertyName === 'opacity') setState('settled')
          }}
          onError={() => setState('error')}
        />
      )}
    </div>
  )
}
