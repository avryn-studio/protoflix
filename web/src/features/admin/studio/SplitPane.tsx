import { useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { t } from '../../../i18n'
import styles from './SplitPane.module.css'

/*
 * A side panel in two parts, as Unreal's: what the module has above (its
 * graphs and variables, or its screens and the blocks of the one shown), what
 * may be added below (the cards, or the blocks). Each part scrolls on its own;
 * the handle between them gives one more room, and the share is kept.
 */

// i18n-ignore: a storage key
const KEY = 'protoflix.studio.split'
const MIN = 0.18
const MAX = 0.82

const read = (name: string, base: number) => {
  try {
    const v = (JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, number>)[name]
    return typeof v === 'number' && v >= MIN && v <= MAX ? v : base
  } catch {
    return base
  }
}

export function SplitPane({ name, top, bottom, base = 0.45 }: { name: string; top: ReactNode; bottom?: ReactNode; base?: number }) {
  const [share, setShareState] = useState(() => read(name, base))
  const box = useRef<HTMLDivElement>(null)
  const dragging = useRef(false)
  const setShare = (v: number) => {
    const next = Math.min(MAX, Math.max(MIN, v))
    setShareState(next)
    try {
      const all = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, number>
      all[name] = next
      localStorage.setItem(KEY, JSON.stringify(all))
    } catch {
      // A full or forbidden storage only forgets the share.
    }
  }
  if (!bottom) {
    return (
      <div className={styles.split}>
        <div className={styles.part}>{top}</div>
      </div>
    )
  }
  return (
    // i18n-ignore: CSS values
    <div ref={box} className={styles.split} style={{ gridTemplateRows: `minmax(0, ${share}fr) auto minmax(0, ${1 - share}fr)` }}>
      <div className={styles.part}>{top}</div>
      <div
        role="separator"
        aria-orientation="horizontal"
        aria-label={t.server.studio.panel.split}
        aria-valuemin={Math.round(MIN * 100)}
        aria-valuemax={Math.round(MAX * 100)}
        aria-valuenow={Math.round(share * 100)}
        tabIndex={0}
        className={styles.handle}
        onPointerDown={(e) => {
          dragging.current = true
          e.currentTarget.setPointerCapture(e.pointerId)
        }}
        onPointerMove={(e) => {
          if (!dragging.current || !box.current) return
          const r = box.current.getBoundingClientRect()
          setShare((e.clientY - r.top) / r.height)
        }}
        onPointerUp={() => (dragging.current = false)}
        onDoubleClick={() => setShare(base)}
        onKeyDown={(e) => {
          if (e.key === 'ArrowUp') setShare(share - 0.05)
          else if (e.key === 'ArrowDown') setShare(share + 0.05)
          else return
          e.preventDefault()
        }}
      />
      <div className={styles.part}>{bottom}</div>
    </div>
  )
}
