import { Eye, EyeOff } from 'lucide-react'
import { useState } from 'react'
import type { InputHTMLAttributes, Ref } from 'react'
import { t } from '../../i18n'
import styles from './Login.module.css'

/**
 * A password field with a button that shows what was typed: on a phone, or with
 * a long password, seeing it is the surest way to type it right.
 */
export function PasswordInput({ ref, ...props }: Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> & { ref?: Ref<HTMLInputElement> }) {
  const [shown, setShown] = useState(false)
  const label = shown ? t.auth.hidePassword : t.auth.showPassword
  return (
    <span className={styles.secretField}>
      <input {...props} ref={ref} type={shown ? 'text' : 'password'} spellCheck={false} autoCapitalize="none" />
      <button type="button" className={styles.eye} onClick={() => setShown((v) => !v)} aria-label={label} title={label} aria-pressed={shown}>
        {shown ? <EyeOff size={18} aria-hidden="true" /> : <Eye size={18} aria-hidden="true" />}
      </button>
    </span>
  )
}
