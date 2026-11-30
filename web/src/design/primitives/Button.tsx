import type { ButtonHTMLAttributes, ReactNode } from 'react'
import styles from './Button.module.css'
import { buttonClass } from './buttonClass'
import type { Size, Variant } from './buttonClass'

/*
 * The one button of the client (frontend.md §3.7).
 * - primary: the page's interactive tone (the film's colour on the home);
 * - contrast: white on dark, the strongest action of a screen (console, dialogs);
 * - secondary, subtle, ghost: lesser actions;
 * - danger: a destructive action, always confirmed elsewhere.
 */

type Props = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: Variant
  size?: Size
  icon?: ReactNode
  /** Waiting for the server: disabled, with a spinner in place of the icon. */
  busy?: boolean
}

export function Button({ variant = 'primary', size = 'md', icon, busy, className, children, disabled, ...rest }: Props) {
  return (
    <button
      className={buttonClass(variant, size, className)}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
      {...rest}
    >
      {busy ? <span className={styles.spinner} aria-hidden="true" /> : icon && <span className={styles.icon}>{icon}</span>}
      {children}
    </button>
  )
}
