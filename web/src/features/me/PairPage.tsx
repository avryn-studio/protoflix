import { Check, Smartphone, Tv } from 'lucide-react'
import { useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'
import { api, ApiError } from '../../lib/api'
import { PhoneSignIn } from './PhoneSignIn'
import styles from './Pair.module.css'

/**
 * Connecting a device to one's account, without typing a password on it: a TV by the
 * code it shows (or the link its QR code opens, which brings the code here), a phone
 * by the QR code shown here.
 */
export function PairPage() {
  const [params] = useSearchParams()
  const [code, setCode] = useState(params.get('code') ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [device, setDevice] = useState<string | null>(null)
  const tp = t.account.pair

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (code.trim().length < 8) return setError(tp.short)
    setBusy(true)
    setError('')
    try {
      const r = await api<{ device_name: string }>('/api/v1/me/pairings', { method: 'POST', body: { code: code.trim() } })
      setDevice(r.device_name)
    } catch (err) {
      // A code the server does not know: mistyped, or no longer shown on the TV.
      setError(err instanceof ApiError && (err.status === 404 || err.status === 410) ? tp.unknown : errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className={styles.page} aria-labelledby="pair-title">
      <header className={styles.head}>
        <h1 id="pair-title">{tp.pageTitle}</h1>
        <p>{tp.pageLead}</p>
      </header>

      <div className={styles.cards}>
        <article className={styles.card} aria-labelledby="pair-tv">
          <span className={styles.icon} aria-hidden="true">
            <Tv size={22} strokeWidth={1.7} />
          </span>
          <h2 id="pair-tv">{tp.title}</h2>
          {device !== null ? (
            <div className={styles.done} role="status">
              <Check size={18} strokeWidth={2.6} aria-hidden="true" />
              <span>{tp.done(device)}</span>
              <button className={styles.again} onClick={() => (setDevice(null), setCode(''))}>
                {tp.another}
              </button>
            </div>
          ) : (
            <form onSubmit={submit} className={styles.form} noValidate>
              <p className={styles.text}>{tp.lead}</p>
              <label className={styles.label} htmlFor="pair-code">
                {tp.code}
              </label>
              <input
                id="pair-code"
                className={styles.code}
                value={code}
                onChange={(e) => (setCode(e.target.value), setError(''))}
                placeholder={tp.example}
                autoFocus
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                maxLength={16}
                aria-invalid={error ? true : undefined}
                aria-describedby={error ? 'pair-wrong' : undefined}
              />
              {error && (
                <p id="pair-wrong" className={styles.wrong}>
                  {error}
                </p>
              )}
              <Button type="submit" busy={busy}>
                {tp.action}
              </Button>
            </form>
          )}
        </article>

        <article className={styles.card} aria-labelledby="pair-phone">
          <span className={styles.icon} aria-hidden="true">
            <Smartphone size={22} strokeWidth={1.7} />
          </span>
          <h2 id="pair-phone">{t.account.phone.title}</h2>
          <p className={styles.text}>{tp.phoneLead}</p>
          <PhoneSignIn bare />
        </article>
      </div>

      <p className={styles.foot}>
        {tp.devicesNote} <Link to="/compte">{tp.devicesLink}</Link>
      </p>
    </section>
  )
}
