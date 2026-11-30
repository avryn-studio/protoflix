import { KeyRound, Smartphone } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { ApiError } from '../../lib/api'
import { authApi } from '../../lib/serverSession'
import { t } from '../../i18n'
import { why } from './authErrors'
import styles from './Login.module.css'

/**
 * The second step of a password sign-in, for an account with double
 * authentication (ADR 0060): the 6 digits of the authenticator app, or one of
 * the recovery codes. Six digits are sent as soon as they are typed.
 */
export function SecondFactorForm({ challenge, onSignedIn, onExpired }: { challenge: string; onSignedIn: () => void; onExpired: (text: string) => void }) {
  const ts = t.auth.secondFactor
  const [recovery, setRecovery] = useState(false)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [wrong, setWrong] = useState(0)
  const form = useRef<HTMLFormElement>(null)
  const input = useRef<HTMLInputElement>(null)
  // A refusal: the form shakes, and the field is ready for the next code.
  useEffect(() => {
    const f = form.current
    if (!wrong || !f) return
    f.removeAttribute('data-wrong')
    void f.offsetWidth
    f.setAttribute('data-wrong', '')
    input.current?.focus()
  }, [wrong])

  const ready = recovery ? code.trim().length >= 8 : code.length === 6
  const send = (value: string) => {
    if (busy) return
    setBusy(true)
    setError('')
    authApi
      .secondFactor(challenge, value.trim())
      .then(onSignedIn)
      .catch((e) => {
        setBusy(false)
        if (e instanceof ApiError && e.code === 'second_factor_expired') return onExpired(ts.expired)
        setError(e instanceof ApiError && e.code === 'second_factor_invalid' ? (recovery ? ts.recoveryInvalid : ts.invalid) : why(e))
        setCode('')
        setWrong(Date.now())
      })
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready) send(code)
  }

  return (
    <>
      <form ref={form} className={styles.form} onSubmit={submit}>
        <p className={styles.factorLead}>{recovery ? ts.recoveryLead : ts.lead}</p>
        <label className={styles.field}>
          <span>{recovery ? ts.recoveryCode : ts.code}</span>
          <input
            ref={input}
            key={recovery ? 'recovery' : 'app'}
            className={styles.code}
            data-case={recovery ? 'as-is' : undefined}
            autoFocus
            inputMode={recovery ? 'text' : 'numeric'}
            autoComplete="one-time-code"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={recovery ? 12 : 6}
            // i18n-ignore: the code's shape
            placeholder={recovery ? 'xxxx-xxxx' : '000000'}
            value={code}
            disabled={busy}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? 'factor-wrong' : undefined}
            onChange={(e) => {
              const v = recovery ? e.target.value : e.target.value.replace(/\D/g, '').slice(0, 6)
              setCode(v)
              setError('')
              if (!recovery && v.length === 6) send(v)
            }}
          />
        </label>
        {error && (
          <p id="factor-wrong" className={styles.fieldWrong} role="alert">
            {error}
          </p>
        )}
        <button type="submit" className={styles.submit} disabled={!ready || busy}>
          {busy ? ts.checking : ts.submit}
        </button>
      </form>
      <button
        type="button"
        className={styles.alt}
        onClick={() => {
          setRecovery((r) => !r)
          setCode('')
          setError('')
        }}
      >
        {recovery ? <Smartphone size={15} aria-hidden="true" /> : <KeyRound size={15} aria-hidden="true" />}
        {recovery ? ts.useApp : ts.useRecovery}
      </button>
    </>
  )
}
