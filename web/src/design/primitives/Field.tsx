import { cloneElement, isValidElement, useId } from 'react'
import type { InputHTMLAttributes, ReactElement, ReactNode, SelectHTMLAttributes } from 'react'
import styles from './Field.module.css'

type ControlProps = { id?: string; 'aria-describedby'?: string; 'aria-invalid'?: boolean }

/*
 * A labelled control with its help and its error (frontend.md §3.7): the
 * label is tied to the control, the help and the error are announced with
 * it (aria-describedby), the error marks it invalid.
 */
export function Field({ label, hint, error, children, inline }: { label: ReactNode; hint?: ReactNode; error?: string; children: ReactElement<ControlProps>; inline?: boolean }) {
  const id = useId()
  const hintId = hint ? `${id}-hint` : undefined
  const errorId = error ? `${id}-error` : undefined
  const control = isValidElement(children)
    ? cloneElement(children, { id, 'aria-describedby': [hintId, errorId].filter(Boolean).join(' ') || undefined, 'aria-invalid': error ? true : undefined })
    : children
  return (
    <div className={styles.field} data-inline={inline || undefined}>
      <span className={styles.text}>
        <label htmlFor={id} className={styles.label}>
          {label}
        </label>
        {hint && (
          <span id={hintId} className={styles.hint}>
            {hint}
          </span>
        )}
      </span>
      <span className={styles.control}>{control}</span>
      {error && (
        <span id={errorId} className={styles.error} role="alert">
          {error}
        </span>
      )}
    </div>
  )
}

export function TextInput(props: InputHTMLAttributes<HTMLInputElement>) {
  return <input {...props} className={[styles.input, props.className].filter(Boolean).join(' ')} />
}

export function Select(props: SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...props} className={[styles.input, styles.select, props.className].filter(Boolean).join(' ')} />
}
