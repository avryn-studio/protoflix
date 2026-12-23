import { Check, Smartphone, Tv } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { t } from '../../i18n'
import { api, ApiError } from '../../lib/api'
import { useMe } from '../../lib/serverSession'
import { PhoneSignIn } from './PhoneSignIn'
import { formatPairCode, pairCodeComplete } from './pairCode'
import styles from './Pair.module.css'

/**
 * Connecting a TV (or a watch) to one's account without typing a password on it. Its QR code
 * opens this page with the code in the address: one question, « Connect the TV? », and one
 * button. Without the QR code, the code is typed here, in one large field that forgives case
 * and dashes. A phone with the ProtoFlix app scans a QR code shown here instead.
 */
export function PairPage() {
  const [params] = useSearchParams()
  const linked = formatPairCode(params.get('code') ?? '')
  const [code, setCode] = useState(linked)
  // From a TV's QR code: the code is only checked, not typed.
  const [confirming, setConfirming] = useState(pairCodeComplete(linked))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [device, setDevice] = useState<string | null>(null)
  // Who shows this code: the link may come from somebody else's screen.
  const [waiting, setWaiting] = useState<{ device_name: string; remote: boolean } | null>(null)
  const me = useMe()
  const tp = t.account.pair

  useEffect(() => {
    if (!pairCodeComplete(linked)) return
    let left = false
    api<{ device_name: string; remote: boolean }>('/api/v1/me/pairings/lookup', { method: 'POST', body: { code: linked } })
      .then((d) => !left && setWaiting(d))
      .catch((err) => {
        if (left || !(err instanceof ApiError && err.status === 404)) return // the question stands without the name
        setError(t.account.pair.unknown)
        setConfirming(false)
      })
    return () => {
      left = true
    }
  }, [linked])

  const approve = async () => {
    if (!pairCodeComplete(code)) return setError(tp.short)
    setBusy(true)
    setError('')
    try {
      const r = await api<{ device_name: string }>('/api/v1/me/pairings', { method: 'POST', body: { code } })
      setDevice(r.device_name)
    } catch (err) {
      // A code the server does not know: mistyped, or no longer shown on the TV. Typed again, here.
      setError(err instanceof ApiError && (err.status === 404 || err.status === 410) ? tp.unknown : errorText(err))
      setConfirming(false)
    } finally {
      setBusy(false)
    }
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    void approve()
  }
  const again = () => {
    setDevice(null)
    setCode('')
    setError('')
    setConfirming(false)
  }

  if (device !== null) {
    return (
      <section className={styles.page} aria-labelledby="pair-title">
        <div className={styles.task} role="status">
          <span className={`${styles.badge} ${styles.badgeDone}`} aria-hidden="true">
            <Check size={30} strokeWidth={2.4} />
          </span>
          <h1 id="pair-title" className={styles.title}>
            {tp.doneTitle(device)}
          </h1>
          <p className={styles.lead}>{tp.doneLead}</p>
          <div className={styles.actions}>
            <Link to="/" className={buttonClass('contrast', 'lg', styles.wide)}>
              {tp.home}
            </Link>
            <Button variant="ghost" size="lg" className={styles.wide} onClick={again}>
              {tp.another}
            </Button>
          </div>
        </div>
      </section>
    )
  }

  return (
    <section className={styles.page} aria-labelledby="pair-title">
      {confirming ? (
        <div className={styles.task}>
          <span className={styles.badge} aria-hidden="true">
            <Tv size={28} strokeWidth={1.7} />
          </span>
          <h1 id="pair-title" className={styles.title}>
            {tp.confirmTitle}
          </h1>
          <p className={styles.lead}>{tp.confirmLead}</p>
          {waiting && (
            <p className={styles.lead} role="status">
              {tp.asks(waiting.device_name)}
              {waiting.remote && ` ${tp.asksRemote}`}
            </p>
          )}
          {/* The code as the TV writes it, sign by sign: compared at a glance. */}
          <p className={styles.tiles} role="img" aria-label={tp.codeLabel(code)}>
            {code.split('').map((c, i) =>
              c === '-' ? (
                <span key={i} className={styles.gap} />
              ) : (
                <span key={i} className={styles.tile}>
                  {c}
                </span>
              ),
            )}
          </p>
          <div className={styles.actions}>
            <Button variant="contrast" size="lg" className={styles.wide} busy={busy} onClick={() => void approve()}>
              {tp.confirm}
            </Button>
            <Button variant="ghost" size="lg" className={styles.wide} onClick={() => (setConfirming(false), setCode(''))}>
              {tp.notSame}
            </Button>
          </div>
          {me && <p className={styles.note}>{tp.confirmAs(me.display_name)}</p>}
        </div>
      ) : (
        <form className={styles.task} onSubmit={submit} noValidate>
          <span className={styles.badge} aria-hidden="true">
            <Tv size={28} strokeWidth={1.7} />
          </span>
          <h1 id="pair-title" className={styles.title}>
            {tp.title}
          </h1>
          <ol className={styles.steps}>
            {tp.steps.map((s, i) => (
              <li key={i}>
                <span className={styles.num} aria-hidden="true">
                  {i + 1}
                </span>
                {s}
              </li>
            ))}
          </ol>
          <label className={styles.label} htmlFor="pair-code">
            {tp.code}
          </label>
          <input
            id="pair-code"
            className={styles.code}
            value={code}
            onChange={(e) => (setCode(formatPairCode(e.target.value)), setError(''))}
            placeholder={tp.example}
            autoFocus
            autoComplete="off"
            autoCapitalize="characters"
            autoCorrect="off"
            enterKeyHint="go"
            spellCheck={false}
            maxLength={12}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? 'pair-wrong' : undefined}
          />
          {error && (
            <p id="pair-wrong" className={styles.wrong} role="alert">
              {error}
            </p>
          )}
          <div className={styles.actions}>
            <Button type="submit" variant="contrast" size="lg" className={styles.wide} busy={busy} disabled={!pairCodeComplete(code)}>
              {tp.action}
            </Button>
          </div>
        </form>
      )}

      {/* The other way in, for a phone that has the app: out of the way of the TV's path. */}
      {!linked && (
        <aside className={styles.phone} aria-labelledby="pair-phone">
          <span className={styles.phoneIcon} aria-hidden="true">
            <Smartphone size={20} strokeWidth={1.7} />
          </span>
          <div className={styles.phoneText}>
            <h2 id="pair-phone">{tp.phoneTitle}</h2>
            <p>{tp.phoneLead}</p>
            <PhoneSignIn bare />
          </div>
        </aside>
      )}

      {/* Said under the question already when a TV's code is being checked. */}
      {!confirming && (
        <p className={styles.foot}>
          {tp.devicesNote} <Link to="/compte#appareils">{tp.devicesLink}</Link>
        </p>
      )}
    </section>
  )
}
