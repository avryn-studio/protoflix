import { Check, Copy, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { Button } from '../../design/primitives/Button'
import { errorText } from '../../api/errors'
import { passwordResetApi } from '../../lib/accounts'
import type { PasswordResetCode as Code } from '../../lib/accounts'
import { formatDate, t } from '../../i18n'
import { PasswordAsk } from './PasswordAsk'
import styles from './PasswordResetCode.module.css'

/**
 * A member who forgot their password (ADR 0056): the administrator creates a one-time code and gives it to
 * them, with the link that opens it. Shown once: the server keeps only its hash. For another administrator,
 * the caller's password first.
 */
export function PasswordResetCode({ accountId, name, admin }: { accountId: string; name: string; admin: boolean }) {
  const [code, setCode] = useState<Code | null>(null)
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState<'' | 'yes' | 'failed'>('')
  const tu = t.manage.users

  const create = () => {
    setBusy(true)
    setError('')
    setCopied('')
    passwordResetApi
      .create(accountId)
      .then(setCode)
      .catch((e) => setError(errorText(e, 'accounts')))
      .finally(() => setBusy(false))
  }
  const link = code ? `${window.location.origin}${code.path}` : ''
  const message = code ? tu.resetMessage(name, link, code.code) : ''
  const copy = () =>
    navigator.clipboard
      .writeText(message)
      .then(() => setCopied('yes'))
      .catch(() => setCopied('failed'))

  if (asking)
    return (
      <PasswordAsk
        why={tu.resetAdminAsk(name)}
        action={tu.resetCreate}
        onCancel={() => setAsking(false)}
        run={(password) =>
          passwordResetApi.create(accountId, password).then((c) => {
            setCode(c)
            setCopied('')
            setAsking(false)
          })
        }
      />
    )

  return (
    <div className={styles.box}>
      {code && (
        <div className={styles.shown}>
          <p className={styles.line}>
            <span>{tu.resetCode}</span>
            <code className={styles.code}>{code.code}</code>
          </p>
          <p className={styles.line}>
            <span>{tu.resetLink}</span>
            <code className={styles.link}>{link}</code>
          </p>
          <p className={styles.note}>{tu.resetExpires(formatDate(code.expires_at, { weekday: 'long', hour: '2-digit', minute: '2-digit' }))}</p>
          {copied === 'failed' && <textarea className={styles.message} readOnly value={message} rows={5} onFocus={(e) => e.target.select()} />}
        </div>
      )}
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
      <div className={styles.actions}>
        {code && (
          <Button size="sm" onClick={copy}>
            {copied === 'yes' ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />}
            {copied === 'yes' ? tu.resetCopied : copied === 'failed' ? tu.resetCopyFailed : tu.resetCopy}
          </Button>
        )}
        <Button variant="secondary" size="sm" onClick={admin ? () => setAsking(true) : create} disabled={busy}>
          <KeyRound size={15} aria-hidden="true" />
          {code ? tu.resetAgain : tu.resetCreate}
        </Button>
      </div>
    </div>
  )
}
