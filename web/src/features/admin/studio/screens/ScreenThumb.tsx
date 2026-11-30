import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import type { Screen, WidgetSpec } from '../model'
import { DesignView } from './DesignView'
import { makeSamples } from './samples'
import styles from './ScreenThumb.module.css'

/*
 * A screen drawn small, filled with examples, in its place: what a module looks
 * like, on the page of drafts. It is a picture: nothing in it answers the pointer.
 */

const none = () => {}

export function ScreenThumb({
  screen,
  placement,
  specs,
  lang,
  assetUrl,
}: {
  screen: Screen
  placement?: string
  specs: WidgetSpec[]
  lang: string
  assetUrl?: (name: string) => string
}) {
  const samples = useMemo(() => makeSamples(screen), [screen])
  // The screen is drawn at the site's width (960), then scaled to the card's.
  const box = useRef<HTMLDivElement>(null)
  const [scale, setScale] = useState(0.3)
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const fit = () => el.clientWidth && setScale(el.clientWidth / 960)
    fit()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(fit)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  return (
    // i18n-ignore: CSS values
    <div ref={box} className={styles.thumb} aria-hidden="true" inert style={{ '--thumb-scale': scale } as CSSProperties}>
      <div className={styles.scaled}>
        <DesignView
          blocks={screen.blocks}
          specs={specs}
          selected={null}
          drag={null}
          lang={lang}
          client="web"
          placement={placement}
          assetUrl={assetUrl ?? (() => '')}
          onSelect={none}
          onDragStart={none}
          onDragEnd={none}
          onDrop={none}
          samples={samples}
        />
      </div>
    </div>
  )
}
