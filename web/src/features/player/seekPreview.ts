import { useEffect, useReducer } from 'react'
import type { CSSProperties } from 'react'
import { previewFrame } from '../../lib/library'
import type { ApiPreviews } from '../../lib/library'

/*
 * The server's seek-bar images (a version's `previews`): sprite sheets, one
 * tile per interval. The browser caches the sheets; the scrubber only loads
 * the one under the pointer and its neighbour, never all of them at once.
 */

/** The sheet holding `positionMs`, and the one next to it on the side the pointer is nearer (if any). */
export function sheetsAround(p: ApiPreviews, positionMs: number): { sheet: string; neighbour?: string } {
  const perSheet = p.columns * p.rows
  const i = Math.max(0, Math.min(p.frames - 1, Math.floor(positionMs / p.interval_ms)))
  const s = Math.floor(i / perSheet)
  const late = i % perSheet >= perSheet / 2
  return { sheet: p.sheets[s], neighbour: p.sheets[late ? s + 1 : s - 1] }
}

/**
 * One tile of a loaded sheet (its natural size in pixels), drawn to fill a box
 * of the tile's aspect, whatever the box's width: the sheet is scaled so a tile
 * is the box's width, and placed in percentages (p% lines up the image's p%
 * with the box's, so the offset x is x / (sheet − tile) of the free span).
 */
export function spriteStyle(frame: ReturnType<typeof previewFrame>, sheetWidth: number, sheetHeight: number): CSSProperties {
  const at = (offset: number, sheet: number, tile: number) => (sheet > tile ? (offset / (sheet - tile)) * 100 : 0)
  return {
    backgroundImage: `url(${JSON.stringify(frame.sheet)})`,
    backgroundSize: `${(sheetWidth / frame.width) * 100}% auto`,
    backgroundPosition: `${at(frame.x, sheetWidth, frame.width)}% ${at(frame.y, sheetHeight, frame.height)}%`,
  }
}

type Size = { width: number; height: number }

// For the page's life: a sheet loaded once is in the browser's cache (sizes kept here),
// one that failed is not asked for again (the preview stays time-only).
const sizes = new Map<string, Size>()
const pending = new Set<string>()
const failed = new Set<string>()
const listeners = new Set<() => void>()

function load(url: string) {
  if (sizes.has(url) || pending.has(url) || failed.has(url)) return
  pending.add(url)
  const img = new Image()
  img.decoding = 'async'
  img.onload = () => {
    pending.delete(url)
    sizes.set(url, { width: img.naturalWidth, height: img.naturalHeight })
    listeners.forEach((f) => f())
  }
  img.onerror = () => {
    pending.delete(url)
    failed.add(url)
  }
  img.src = url
}

/**
 * The size of `sheet` once it is loaded (undefined while it loads or if it
 * failed); loads it and `neighbour` if they are not yet.
 */
export function useSheet(sheet: string | undefined, neighbour: string | undefined): Size | undefined {
  const [, bump] = useReducer((x: number) => x + 1, 0)
  useEffect(() => {
    listeners.add(bump)
    return () => {
      listeners.delete(bump)
    }
  }, [])
  useEffect(() => {
    if (sheet) load(sheet)
    if (neighbour) load(neighbour)
  }, [sheet, neighbour])
  return sheet ? sizes.get(sheet) : undefined
}
