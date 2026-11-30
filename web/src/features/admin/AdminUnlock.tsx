import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import type { FormEvent } from 'react'
import { ApiError } from '../../lib/api'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { Field, TextInput } from '../../design/primitives/Field'
import { authApi, refreshServerSession } from '../../lib/serverSession'
import { t } from '../../i18n'
import styles from './AdminUnlock.module.css'

/**
 * An admin who came in with the quick code: watching is open, managing the
 * server asks for the password once, until the session is locked again.
 */
export function AdminUnlock({ name }: { name: string }) {
  const tu = t.manage.adminUnlock
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!password || busy) return
    setBusy(true)
    setError('')
    try {
      await authApi.confirmPassword(password)
      // The rights come back on the session: read who we are again.
      await refreshServerSession()
    } catch (err) {
      setBusy(false)
      setPassword('')
      setError(err instanceof ApiError && err.code === 'invalid_credentials' ? tu.wrong : errorText(err))
    }
  }

  return (
    <div className={styles.page}>
      <form className={styles.card} onSubmit={submit}>
        <span className={styles.icon} aria-hidden="true">
          <ShieldCheck size={24} strokeWidth={1.6} />
        </span>
        <h1 className={styles.title}>{tu.title}</h1>
        <p className={styles.lead}>{tu.lead(name)}</p>
        <Field label={tu.password} error={error || undefined}>
          <TextInput type="password" autoComplete="current-password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <Button type="submit" variant="contrast" busy={busy} disabled={!password}>
          {tu.confirm}
        </Button>
        <p className={styles.note}>{tu.until}</p>
      </form>
    </div>
  )
}
