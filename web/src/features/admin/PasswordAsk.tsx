import { useState } from 'react'
import type { FormEvent } from 'react'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { TextInput } from '../../design/primitives/Field'
import { t } from '../../i18n'
import { ApiError } from '../../lib/api'
import styles from './PasswordResetCode.module.css'

/** The administrator's own password, asked before what opens the server's administration (audit 2026-12). */
export function PasswordAsk({ why, action, run, onCancel }: { why: string; action: string; run: (password: string) => Promise<unknown>; onCancel: () => void }) {
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!password || busy) return
    setBusy(true)
    setError('')
    run(password).catch((err) => {
      setError(err instanceof ApiError && err.code === 'invalid_credentials' ? t.account.dataExport.passwordWrong : errorText(err, 'accounts'))
      setBusy(false)
    })
  }
  return (
    <form className={styles.box} onSubmit={submit}>
      <p className={styles.ask}>{why}</p>
      <TextInput
        type="password"
        autoComplete="current-password"
        autoFocus
        aria-label={t.account.password.current}
        aria-invalid={error ? true : undefined}
        value={password}
        onChange={(e) => {
          setPassword(e.target.value)
          setError('')
        }}
      />
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
      <div className={styles.actions}>
        <Button type="submit" size="sm" busy={busy} disabled={!password}>
          {action}
        </Button>
        <Button type="button" variant="secondary" size="sm" onClick={onCancel}>
          {t.common.cancel}
        </Button>
      </div>
    </form>
  )
}
