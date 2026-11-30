import type { CSSProperties } from 'react'
import styles from './Skeleton.module.css'

/** A placeholder of the content's own shape while it loads (no layout jump when it arrives). */
export function Skeleton({ shape = 'line', width, height, count = 1 }: { shape?: 'line' | 'poster' | 'card' | 'circle'; width?: number | string; height?: number | string; count?: number }) {
  return (
    <>
      {Array.from({ length: count }, (_, i) => (
        <span key={i} className={styles.skeleton} data-shape={shape} style={{ width, height, '--i': i } as CSSProperties} aria-hidden="true" />
      ))}
    </>
  )
}
