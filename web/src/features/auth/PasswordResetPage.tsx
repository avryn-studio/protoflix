import { ArrowLeft } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties, FormEvent } from 'react'
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom'
import { Logo } from '../../components/layout/Logo'
import { ApiError } from '../../lib/api'
import { passwordResetApi } from '../../lib/accounts'
import type { PasswordResetInfo } from '../../lib/accounts'
import { refreshServerSession, useServerSession } from '../../lib/serverSession'
import { t } from '../../i18n'
import { challengeOf, why } from './authErrors'
import { SecondFactorForm } from './SecondFactor'
import styles from './Login.module.css'
import own from './Invite.module.css'

/** The page's refusals: a code that no longer works is said for a person, not by the server's words. */
const say = (e: unknown) => {
  if (!(e instanceof ApiError) || e.code !== 'password_reset_invalid') return why(e)
  // i18n-ignore: the server's message, matched
  return e.message.includes('no account uses the email') ? t.auth.reset.noAccount : t.auth.reset.invalid
}

/**
 * A forgotten password (ADR 0056). Without a code: who to ask for one — the administrator for a member,
 * the server itself for the administrator. With one (after "#" in the link, or typed): the account it
 * opens, then the new password, which signs in.
 */
export function PasswordResetPage() {
  const session = useServerSession()
  const { hash } = useLocation()
  // The link's code, after "#": the browser never sends it, so no log keeps it.
  const [linkCode] = useState(() => decodeURIComponent(hash.slice(1)).trim())
  const [code, setCode] = useState(linkCode)
  const [info, setInfo] = useState<PasswordResetInfo | null>(null)
  const [busy, setBusy] = useState(!!linkCode)
  const [error, setError] = useState('')

  const check = (c: string) => {
    if (!c.trim()) return
    setBusy(true)
    setError('')
    passwordResetApi
      .lookup(c.trim())
      .then(setInfo)
      .catch((e) => setError(say(e)))
      .finally(() => setBusy(false))
  }
  // A link opens with its code: checked at once, and taken off the address so the history does not keep it.
  const ready = session.state === 'signed_out' || session.state === 'signed_in'
  useEffect(() => {
    if (!linkCode || !ready) return
    window.history.replaceState(window.history.state, '', window.location.pathname)
    passwordResetApi
      .lookup(linkCode)
      .then(setInfo)
      .catch((e) => setError(say(e)))
      .finally(() => setBusy(false))
  }, [linkCode, ready])

  if (session.state === 'checking') return <div className={styles.page} />
  if (session.state === 'absent') return <Navigate to="/connexion" replace />

  const tr = t.auth.reset
  return (
    <main className={styles.page}>
      <div className={styles.brand}>
        <Logo />
      </div>
      {info ? (
        <NewPassword code={code} info={info} onInvalid={(text) => (setInfo(null), setError(text))} />
      ) : (
        <form
          className={own.card}
          onSubmit={(e) => {
            e.preventDefault()
            check(code)
          }}
        >
          <h1 className={own.title}>{tr.forgotTitle}</h1>
          <p className={own.lead}>{tr.forgotLead}</p>
          <div className={own.fields}>
            <div className={styles.codeWhere}>
              <p>
                <strong>{tr.memberTitle}</strong> · {tr.memberText}
              </p>
              <p>
                <strong>{tr.adminTitle}</strong> · {tr.adminText}
              </p>
              <code>{tr.adminCommands[0]}</code>
              <p>{tr.adminOr}</p>
              <code>{tr.adminCommands[1]}</code>
              <p>{tr.adminOrWindows}</p>
              <code>{tr.adminCommands[2]}</code>
            </div>
            <label className={styles.field}>
              <span>{tr.code}</span>
              <input
                className={styles.code}
                autoFocus
                autoComplete="one-time-code"
                autoCapitalize="characters"
                spellCheck={false}
                maxLength={32}
                value={code}
                aria-invalid={error ? true : undefined}
                aria-describedby={error ? 'reset-wrong' : undefined}
                onChange={(e) => {
                  setCode(e.target.value)
                  setError('')
                }}
              />
            </label>
          </div>
          {error && (
            <p id="reset-wrong" className={own.error} role="alert">
              {error}
            </p>
          )}
          <button type="submit" className={styles.submit} disabled={!code.trim() || busy}>
            {busy ? tr.checking : tr.check}
          </button>
          <Link to="/connexion" className={styles.alt}>
            <ArrowLeft size={15} aria-hidden="true" />
            {tr.back}
          </Link>
        </form>
      )}
    </main>
  )
}

function NewPassword({ code, info, onInvalid }: { code: string; info: PasswordResetInfo; onInvalid: (text: string) => void }) {
  const navigate = useNavigate()
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // The new password is set; the account also asks for its second factor (ADR 0060).
  const [challenge, setChallenge] = useState<string | null>(null)
  const [expired, setExpired] = useState(false)
  const tr = t.auth.reset
  const mismatch = confirm.length >= password.length && confirm.length > 0 && confirm !== password
  const ready = password.length >= 8 && confirm === password && !busy

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready) return
    setBusy(true)
    setError('')
    passwordResetApi
      .redeem(code.trim(), password)
      .then(() => refreshServerSession())
      .then(() => navigate('/', { viewTransition: true }))
      .catch((e) => {
        setBusy(false)
        const c = challengeOf(e)
        if (c) return setChallenge(c)
        // Used or expired meanwhile: back to the code.
        if (e instanceof ApiError && e.code === 'password_reset_invalid') onInvalid(say(e))
        else setError(why(e))
      })
  }

  if (challenge) {
    return (
      <div className={own.card} style={{ '--hue': info.color || undefined } as CSSProperties}>
        <span className={own.avatar} aria-hidden="true">
          {info.display_name[0]?.toUpperCase() ?? '?'}
        </span>
        <p className={own.kicker}>{tr.kicker(info.email)}</p>
        <h1 className={own.title}>{t.auth.secondFactor.title}</h1>
        {expired ? (
          <>
            <p className={own.error} role="alert">
              {tr.secondFactorExpired}
            </p>
            <Link to="/connexion" className={styles.submit}>
              {tr.toSignIn}
            </Link>
          </>
        ) : (
          <>
            <p className={own.lead}>{tr.secondFactorLead}</p>
            <SecondFactorForm
              challenge={challenge}
              onSignedIn={() => refreshServerSession().then(() => navigate('/', { viewTransition: true }))}
              onExpired={() => setExpired(true)}
            />
          </>
        )}
      </div>
    )
  }

  return (
    <form className={own.card} style={{ '--hue': info.color || undefined } as CSSProperties} onSubmit={submit}>
      <span className={own.avatar} aria-hidden="true">
        {info.display_name[0]?.toUpperCase() ?? '?'}
      </span>
      <p className={own.kicker}>{tr.kicker(info.email)}</p>
      <h1 className={own.title}>{tr.title(info.display_name)}</h1>
      <p className={own.lead}>{tr.lead}</p>
      {/* For the browser's password manager: which account the new password is for. */}
      <input type="email" autoComplete="username" value={info.email} readOnly hidden />
      <div className={own.fields}>
        <label className={styles.field}>
          <span>{tr.password}</span>
          <input type="password" autoComplete="new-password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <label className={styles.field}>
          <span>{tr.confirm}</span>
          <input
            type="password"
            autoComplete="new-password"
            value={confirm}
            aria-invalid={mismatch || undefined}
            aria-describedby={mismatch ? 'reset-mismatch' : undefined}
            onChange={(e) => setConfirm(e.target.value)}
          />
          {mismatch && (
            <span id="reset-mismatch" className={styles.fieldWrong}>
              {tr.mismatch}
            </span>
          )}
        </label>
      </div>
      {error && (
        <p className={own.error} role="alert">
          {error}
        </p>
      )}
      <button type="submit" className={styles.submit} disabled={!ready}>
        {busy ? tr.saving : tr.save}
      </button>
    </form>
  )
}
