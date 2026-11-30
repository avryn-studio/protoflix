import { Film } from 'lucide-react'
import type { CSSProperties, ComponentType } from 'react'
import styles from './Blank.module.css'

type Props = {
  /** The title's dominant colour when known: the ground stays in its light. */
  tint?: string
  /** An image is on its way: a slow sweep says so. Without it, the image does not exist. */
  loading?: boolean
  /** The kind of thing missing (a film, a library…), drawn small and faint. */
  icon?: ComponentType<{ size?: number; strokeWidth?: number; 'aria-hidden'?: boolean }> | null
  className?: string
}

/**
 * Where a picture goes and is not there yet, or not at all: a plain ground
 * in the title's colour, never a drawn scene that would pass for the film.
 */
export function Blank({ tint, loading, icon: Icon = Film, className }: Props) {
  return (
    <span
      className={`${styles.blank} ${className ?? ''}`}
      data-loading={loading || undefined}
      style={tint ? ({ '--blank': tint } as CSSProperties) : undefined}
      aria-hidden="true"
    >
      {!loading && Icon && (
        <span className={styles.mark}>
          <Icon size={22} strokeWidth={1.5} aria-hidden />
        </span>
      )}
    </span>
  )
}
