import type { ButtonHTMLAttributes, ReactNode } from 'react'
import styles from './IconButton.module.css'

type Props = ButtonHTMLAttributes<HTMLButtonElement> & {
  /** Accessible name, also shown as the tooltip. */
  label: string
  children: ReactNode
  size?: 'sm' | 'md' | 'lg'
  /** tone: filled with the page's interactive tone (the film's colour on the home). */
  variant?: 'secondary' | 'floating' | 'tone'
  /** topStart anchors the tooltip's left edge, for buttons near a clipping edge. */
  tooltip?: 'top' | 'topStart' | 'bottom' | 'none'
}

/** Round icon-only control with a pill tooltip. */
export function IconButton({
  label,
  children,
  size = 'md',
  variant = 'secondary',
  tooltip = 'top',
  className,
  ...rest
}: Props) {
  return (
    <button
      aria-label={label}
      className={[styles.btn, styles[size], styles[variant], className].filter(Boolean).join(' ')}
      {...rest}
    >
      {children}
      {tooltip !== 'none' && (
        <span className={`${styles.tip} ${styles[tooltip]}`} aria-hidden="true">
          {label}
        </span>
      )}
    </button>
  )
}
