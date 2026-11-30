import type { CSSProperties } from 'react'
import styles from './Switch.module.css'

/*
 * An on/off control (frontend.md §3.7). Its name is mandatory: from a
 * visible label around it (wrap it in <label>) or from `label`.
 * `hue` tints the "on" state (a module's colour); green otherwise.
 */
type Props = {
  checked: boolean
  onChange: (on: boolean) => void
  /** Accessible name when no visible <label> wraps the switch. */
  label?: string
  disabled?: boolean
  hue?: string
  size?: 'sm' | 'md'
  id?: string
}

export function Switch({ checked, onChange, label, disabled, hue, size = 'md', id }: Props) {
  return (
    <input
      id={id}
      type="checkbox"
      role="switch"
      aria-label={label}
      aria-checked={checked}
      className={styles.switch}
      data-size={size}
      style={hue ? ({ '--switch-on': hue } as CSSProperties) : undefined}
      checked={checked}
      disabled={disabled}
      onChange={(e) => onChange(e.target.checked)}
    />
  )
}
