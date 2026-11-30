import { Check, Copy, Download, ShieldCheck } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { FormEvent } from 'react'
import { errorText } from '../../api/errors'
import { ApiError } from '../../lib/api'
import { encodeQr, qrPath } from '../../lib/qr'
import { secondFactorApi } from '../../lib/accounts'
import { authApi, refreshServerSession } from '../../lib/serverSession'
import { t } from '../../i18n'
import styles from './Me.module.css'
import own from './SecondFactor.module.css'

type Action = 'enable' | 'codes' | 'disable'
type Step = { at: 'idle' } | { at: 'password'; action: Action } | { at: 'scan'; secret: string; uri: string } | { at: 'codes'; codes: string[] }

/** The server's refusals here, said for a person. */
const say = (e: unknown) => {
  const ts = t.account.secondFactor
  if (e instanceof ApiError && e.code === 'invalid_credentials') return ts.passwordWrong
  if (e instanceof ApiError && e.code === 'second_factor_invalid') return ts.codeWrong
  return errorText(e, 'accounts')
}

/**
 * One's own call with the password: a session opened by quick code is refused
 * (403) until the password is confirmed, which the person just typed: confirmed,
 * then asked again.
 */
async function withPassword<T>(password: string, call: (password: string) => Promise<T>): Promise<T> {
  try {
    return await call(password)
  } catch (e) {
    if (!(e instanceof ApiError) || e.status !== 403) throw e
    await authApi.confirmPassword(password)
    return call(password)
  }
}

/** The secret, by groups of four: what is typed into an app that cannot read the QR code. */
const grouped = (secret: string) => secret.replace(/(.{4})(?=.)/g, '$1 ')

/**
 * Double authentication (ADR 0060), in « Mon compte › Connexion »: never
 * required. On: new recovery codes, or off, with the password. Off: the
 * password, then the QR code for the app, a first code, and the recovery codes
 * shown once.
 */
export function SecondFactorSettings({ on }: { on: boolean }) {
  const ts = t.account.secondFactor
  const [step, setStep] = useState<Step>({ at: 'idle' })
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const reset = () => {
    setStep({ at: 'idle' })
    setPassword('')
    setCode('')
    setError('')
  }
  const run = <T,>(p: Promise<T>, then: (v: T) => void) => {
    setBusy(true)
    setError('')
    p.then(then)
      .catch((e) => setError(say(e)))
      .finally(() => setBusy(false))
  }

  const withThePassword = (e: FormEvent, action: Action) => {
    e.preventDefault()
    if (!password || busy) return
    if (action === 'enable') run(withPassword(password, secondFactorApi.start), (r) => (setPassword(''), setStep({ at: 'scan', secret: r.secret, uri: r.otpauth_uri })))
    if (action === 'codes') run(withPassword(password, secondFactorApi.newCodes), (r) => (setPassword(''), setStep({ at: 'codes', codes: r.recovery_codes })))
    if (action === 'disable')
      run(
        withPassword(password, secondFactorApi.disable).then(() => refreshServerSession()),
        reset,
      )
  }

  // i18n-ignore: step names
  const ask = { enable: () => setStep({ at: 'password', action: 'enable' }), codes: () => setStep({ at: 'password', action: 'codes' }), disable: () => setStep({ at: 'password', action: 'disable' }) }

  const field = (
    <div className={own.row}>
      <span className={own.state} data-on={on || undefined}>
        {on && <ShieldCheck size={14} aria-hidden="true" />}
        {on ? ts.on : ts.off}
      </span>
      {step.at === 'idle' &&
        (on ? (
          <span className={own.buttons}>
            <button className={styles.ghost} onClick={ask.codes}>
              {ts.newCodes}
            </button>
            <button className={styles.ghost} onClick={ask.disable}>
              {ts.disable}
            </button>
          </span>
        ) : (
          <button className={styles.ghost} onClick={ask.enable}>
            {ts.enable}
          </button>
        ))}
    </div>
  )

  return (
    <div className={own.wrap}>
      {field}

      {step.at === 'password' && (
        <form className={own.passwordForm} onSubmit={(e) => withThePassword(e, step.action)}>
          <p className={own.ask}>{step.action === 'enable' ? ts.askEnable : step.action === 'codes' ? ts.askCodes : ts.askDisable}</p>
          <input
            type="password"
            className={styles.textInput}
            autoComplete="current-password"
            autoFocus
            placeholder={t.account.password.current}
            aria-label={t.account.password.current}
            value={password}
            onChange={(e) => {
              setPassword(e.target.value)
              setError('')
            }}
          />
          <button type="submit" className={step.action === 'disable' ? styles.danger : styles.pill} disabled={!password || busy}>
            {busy ? ts.checking : step.action === 'enable' ? t.common.continue : step.action === 'codes' ? ts.newCodes : ts.disable}
          </button>
          <button type="button" className={styles.ghost} onClick={reset}>
            {t.common.cancel}
          </button>
          {error && (
            <p className={styles.formError} role="alert">
              {error}
            </p>
          )}
        </form>
      )}

      {step.at === 'scan' && (
        <Scan
          secret={step.secret}
          uri={step.uri}
          code={code}
          busy={busy}
          error={error}
          onCode={(c) => {
            setCode(c)
            setError('')
          }}
          onConfirm={() =>
            run(secondFactorApi.confirm(code), (r) => {
              setCode('')
              setStep({ at: 'codes', codes: r.recovery_codes })
              // On from now: the page says so even if the codes are left open.
              void refreshServerSession()
            })
          }
          onCancel={reset}
        />
      )}

      {step.at === 'codes' && (
        <RecoveryCodes
          codes={step.codes}
          onDone={() => {
            reset()
            void refreshServerSession()
          }}
        />
      )}
    </div>
  )
}

function Scan({ secret, uri, code, busy, error, onCode, onConfirm, onCancel }: { secret: string; uri: string; code: string; busy: boolean; error: string; onCode: (c: string) => void; onConfirm: () => void; onCancel: () => void }) {
  const ts = t.account.secondFactor
  const qr = useMemo(() => {
    const c = encodeQr(uri)
    return { path: qrPath(c), size: c.size + 8 }
  }, [uri])
  return (
    <div className={own.panel}>
      <div className={own.qr}>
        <svg viewBox={`0 0 ${qr.size} ${qr.size}`} role="img" aria-label={ts.qrLabel} shapeRendering="crispEdges">
          <rect width={qr.size} height={qr.size} fill="white" />
          <path d={qr.path} fill="black" />
        </svg>
      </div>
      <form
        className={own.side}
        onSubmit={(e) => {
          e.preventDefault()
          if (code.length === 6 && !busy) onConfirm()
        }}
      >
        <ol className={own.steps}>
          <li>{ts.scan}</li>
          <li>
            {ts.orType}
            <code className={own.secret}>{grouped(secret)}</code>
          </li>
          <li>{ts.typeCode}</li>
        </ol>
        <div className={own.confirm}>
          <input
            className={styles.codeInput}
            data-wide=""
            inputMode="numeric"
            autoComplete="one-time-code"
            autoFocus
            maxLength={6}
            // i18n-ignore: the code's shape
            placeholder="000000"
            aria-label={ts.firstCode}
            aria-invalid={error ? true : undefined}
            value={code}
            onChange={(e) => onCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
          />
          <button type="submit" className={styles.pill} disabled={code.length !== 6 || busy}>
            {busy ? ts.checking : ts.turnOn}
          </button>
          <button type="button" className={styles.ghost} onClick={onCancel}>
            {t.common.cancel}
          </button>
        </div>
        {error && (
          <p className={styles.formError} role="alert">
            {error}
          </p>
        )}
      </form>
    </div>
  )
}

/** The ten recovery codes, shown this once: copied or downloaded, then « noted ». */
function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const ts = t.account.secondFactor
  const [noted, setNoted] = useState(false)
  const [copied, setCopied] = useState(false)
  const text = `${ts.fileHeader}\n\n${codes.join('\n')}\n`
  const copy = () => {
    void navigator.clipboard?.writeText(text).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    })
  }
  const download = () => {
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = ts.fileName
    a.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  return (
    <div className={own.codesPanel} role="group" aria-labelledby="recovery-title">
      <p id="recovery-title" className={own.codesTitle}>
        {ts.codesTitle}
      </p>
      <p className={own.codesLead}>{ts.codesLead}</p>
      <ul className={own.codes}>
        {codes.map((c) => (
          <li key={c}>
            <code>{c}</code>
          </li>
        ))}
      </ul>
      <div className={own.buttons}>
        <button className={styles.ghost} onClick={copy}>
          {copied ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
          {copied ? ts.copied : ts.copy}
        </button>
        <button className={styles.ghost} onClick={download}>
          <Download size={14} aria-hidden="true" />
          {ts.download}
        </button>
      </div>
      <label className={own.noted}>
        <input type="checkbox" checked={noted} onChange={(e) => setNoted(e.target.checked)} />
        {ts.noted}
      </label>
      <button className={styles.pill} disabled={!noted} onClick={onDone}>
        {t.common.done}
      </button>
    </div>
  )
}
