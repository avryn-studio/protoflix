import type { CSSProperties, ReactNode } from 'react'
import { Photo } from '../../components/Photo'
import type { TitleDetail } from '../../data/titles'
import styles from './Me.module.css'

/**
 * A title's picture in a landscape frame: its key art or still when it has
 * one, else its poster standing on a wash of its own colour.
 */
export function Art({ t, sizes, focusX, className }: { t: TitleDetail; sizes: string; focusX?: number; className?: string }) {
  if (t.backdrop) {
    return (
      <Photo
        name={t.backdrop}
        kind={t.backdropKind ?? 'backdrop'}
        sizes={sizes}
        fallback={t.artwork}
        focusX={focusX ?? t.focusX}
        focusY={0.25}
        className={className}
      />
    )
  }
  return (
    <span className={`${styles.posterWash} ${className ?? ''}`} style={{ '--tint': t.tint } as CSSProperties}>
      <Photo name={t.poster} kind="poster" sizes="160px" fallback={t.artwork} className={styles.posterInset} />
    </span>
  )
}

export function PageHead({ title, sub, children }: { title: string; sub?: ReactNode; children?: ReactNode }) {
  return (
    <header className={styles.head}>
      <div>
        <h1 className={styles.title}>{title}</h1>
        {sub && <p className={styles.sub}>{sub}</p>}
      </div>
      {children && <div className={styles.headTools}>{children}</div>}
    </header>
  )
}
