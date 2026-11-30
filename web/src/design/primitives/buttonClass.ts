import styles from './Button.module.css'

export type Variant = 'primary' | 'contrast' | 'secondary' | 'ghost' | 'subtle' | 'danger'
export type Size = 'md' | 'lg' | 'sm'

/** The button's look, for something that is not a <button> (a router Link). */
export function buttonClass(variant: Variant = 'primary', size: Size = 'md', className?: string) {
  return [styles.btn, styles[variant], styles[size], className].filter(Boolean).join(' ')
}
