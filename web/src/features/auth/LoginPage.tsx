import { ArrowLeft, Delete, KeyRound, Plus, UserRound, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties, FormEvent } from 'react'
import { flushSync } from 'react-dom'
import { Link, Navigate, useNavigate } from 'react-router-dom'
import { Logo } from '../../components/layout/Logo'
import { usePageTitle } from '../../lib/title'
import { ApiError } from '../../lib/api'
import { DEMO_PASSWORD, DEMO_PIN, forgetOnDevice, roleLabel, signIn, useDevice, useHousehold } from '../../lib/household'
import { authApi, forgetSessionEnd, refreshServerSession, sessionEndedAt, useServerSession } from '../../lib/serverSession'
import type { RememberedAccount } from '../../lib/serverSession'
import type { Member } from '../../lib/household'
import { getLocale, LOCALES, localeNames, setLocale, t, useLocale } from '../../i18n'
import { Segmented } from '../../design/primitives/Segmented'
import { PasswordInput } from './PasswordInput'
import { NewAccount } from './NewAccount'
import { challengeOf, why } from './authErrors'
import { SecondFactorForm } from './SecondFactor'
import { saveServerLocale } from '../../lib/languageSettings'
import { pendingDeviceCode } from '../me/pairCode'
import styles from './Login.module.css'

/** Where signing in leads: a page of this site that sent here, the page a session ended on, or the home. */
const afterSignIn = () => {
  const from: unknown = window.history.state?.usr?.from ?? sessionEndedAt()
  return typeof from === 'string' && from.startsWith('/') && !from.startsWith('//') && !from.startsWith('/connexion') ? from : '/'
}


/** Morph between the grid and the unlock view: the avatar travels, the rest cross-fades. */
function transition(update: () => void) {
  const doc = document as Document & { startViewTransition?: (cb: () => void) => unknown }
  // i18n-ignore: media query
  if (doc.startViewTransition && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    doc.startViewTransition(() => flushSync(update))
  } else update()
}

const vt = (id: string) => ({ viewTransitionName: `account-${id}` }) as CSSProperties

/** Quick code: four dots and a keypad, right beside the avatar. Keyboard digits work too. */
function Digicode({ onSubmit, error }: { onSubmit: (code: string) => void; error: number }) {
  const [code, setCode] = useState('')
  // The ref holds the code between renders, so fast typing never drops a digit.
  const typed = useRef('')
  const timer = useRef(0)

  const press = (d: string) => {
    if (typed.current.length >= 4) return
    typed.current += d
    setCode(typed.current)
    if (typed.current.length === 4) {
      const value = typed.current
      timer.current = window.setTimeout(() => {
        typed.current = ''
        setCode('')
        onSubmit(value)
      }, 200)
    }
  }
  const erase = () => {
    typed.current = typed.current.slice(0, -1)
    setCode(typed.current)
  }

  const keys = useRef<(e: KeyboardEvent) => void>(() => {})
  useEffect(() => {
    keys.current = (e) => {
      if (/^\d$/.test(e.key)) press(e.key)
      else if (e.key === 'Backspace') erase()
    }
  })
  useEffect(() => {
    const on = (e: KeyboardEvent) => keys.current(e)
    window.addEventListener('keydown', on)
    return () => {
      window.removeEventListener('keydown', on)
      window.clearTimeout(timer.current)
    }
  }, [])

  return (
    <div className={styles.digicode}>
      <div className={styles.dots} key={error} data-wrong={error ? '' : undefined} aria-live="polite" aria-label={t.auth.login.digits(code.length)}>
        {[0, 1, 2, 3].map((i) => (
          <span key={i} className={styles.dot} data-on={i < code.length || undefined} />
        ))}
      </div>
      <div className={styles.pad}>
        {['1', '2', '3', '4', '5', '6', '7', '8', '9'].map((d, i) => (
          <button key={d} className={styles.key} onClick={() => press(d)} style={{ '--i': i } as CSSProperties}>
            {d}
          </button>
        ))}
        <span />
        <button className={styles.key} onClick={() => press('0')} style={{ '--i': 10 } as CSSProperties}>
          0
        </button>
        <button className={`${styles.key} ${styles.keyGhost}`} onClick={erase} aria-label={t.auth.login.erase} style={{ '--i': 11 } as CSSProperties}>
          <Delete size={20} />
        </button>
      </div>
    </div>
  )
}

function PasswordForm({ withEmail, onSubmit, error }: { withEmail?: boolean; onSubmit: (email: string, password: string) => void; error: number }) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const form = useRef<HTMLFormElement>(null)
  const secret = useRef<HTMLInputElement>(null)
  // A refusal: the form shakes again, and the password is selected, ready to be typed again.
  useEffect(() => {
    const f = form.current
    if (!error || !f) return
    f.removeAttribute('data-wrong')
    void f.offsetWidth
    f.setAttribute('data-wrong', '')
    secret.current?.focus()
    secret.current?.select()
  }, [error])
  const submit = (e: FormEvent) => {
    e.preventDefault()
    onSubmit(email, password)
  }
  return (
    <form ref={form} className={styles.form} onSubmit={submit}>
      {withEmail && (
        <label className={styles.field}>
          <span>{t.auth.email}</span>
          <input type="email" autoComplete="username" autoFocus value={email} onChange={(e) => setEmail(e.target.value)} />
        </label>
      )}
      <label className={styles.field}>
        <span>{t.auth.password}</span>
        <PasswordInput ref={secret} autoComplete="current-password" autoFocus={!withEmail} value={password} onChange={(e) => setPassword(e.target.value)} />
      </label>
      <button type="submit" className={styles.submit} disabled={!password || (withEmail && !email)}>
        {t.auth.login.submit}
      </button>
    </form>
  )
}

/**
 * Sign-in: one account per person, the same to watch and to manage. With a
 * server, its accounts and rules apply; without one (front-end alone), the
 * demo accounts of this browser stand in.
 */
export function LoginPage() {
  const session = useServerSession()
  if (session.state === 'checking') return null
  // Already in (or just signed in): on to the page that sent here, a TV's code with it.
  if (session.state === 'signed_in') return <Navigate to={afterSignIn()} replace />
  return session.state === 'absent' ? <DemoLogin /> : <ServerLogin />
}

/* ---------- The real server ---------- */

function ServerLogin() {
  const navigate = useNavigate()
  const [setup, setSetup] = useState<boolean | null>(null)
  const [serverName, setServerName] = useState('')
  const [accounts, setAccounts] = useState<RememberedAccount[] | null>(null)
  const [chosen, setChosen] = useState<string | null>(null)
  const [usePassword, setUsePassword] = useState(false)
  const [error, setError] = useState(0)
  const [message, setMessage] = useState('')
  const [locked, setLocked] = useState(false)
  const [manage, setManage] = useState(false)
  const [leaving, setLeaving] = useState(false)
  // A password was right and the account asks for its second factor (ADR 0060).
  const [challenge, setChallenge] = useState<string | null>(null)

  const load = useCallback(() => {
    authApi
      .info()
      .then((i) => {
        setSetup(!!i.setup_required)
        setServerName(i.name ?? '')
      })
      .catch(() => setSetup(false))
    authApi
      .remembered()
      .then((list) => {
        setAccounts(list)
        if (list.length === 0) setChosen('other')
      })
      .catch(() => {
        setAccounts([])
        setChosen('other')
      })
  }, [])
  useEffect(load, [load])

  const account = accounts?.find((a) => a.account_id === chosen)
  const choose = (id: string | null) =>
    transition(() => {
      setChosen(id)
      setUsePassword(false)
      setError(0)
      setMessage('')
      setLocked(false)
      setChallenge(null)
    })

  // Once the server opened the session, the app reads the account from it.
  const enter = async () => {
    // Read before the session refreshes: once signed in, this page hands over and the page that sent here is
    // no longer in the history's state (a TV's code was lost this way).
    const to = afterSignIn()
    setLeaving(true)
    await refreshServerSession()
    forgetSessionEnd()
    window.setTimeout(() => navigate(to, { viewTransition: true }), 300)
  }
  const fail = (e: unknown) => {
    const c = challengeOf(e)
    if (c) {
      setMessage('')
      transition(() => setChallenge(c))
      return
    }
    if (e instanceof ApiError && e.code === 'quick_code_locked') setLocked(true)
    // A known account gives only its password: the address is not in question.
    setMessage(account && e instanceof ApiError && e.code === 'invalid_credentials' ? t.auth.errors.passwordWrong : why(e))
    setError(Date.now())
  }
  const attempt = (p: Promise<unknown>) => p.then(enter).catch(fail)

  if (setup === null || accounts === null) return <div className={styles.page} />
  if (setup) return <FirstRun onDone={enter} serverName={serverName} />

  const quick = account && account.unlock_methods.includes('quick_code') && !usePassword && !locked
  // Nobody signed in on this browser yet: a welcome, not « another account ».
  const first = !account && accounts.length === 0
  const ended = sessionEndedAt() !== null
  // Here from a TV's QR code: said on every step, so the code is not thought lost on the way.
  const device = pendingDeviceCode(afterSignIn())
  const forDevice = device !== null && (
    <p className={styles.notice} data-tone="info">
      {device ? t.auth.login.forDevice(device) : t.auth.login.forDeviceNoCode}
    </p>
  )

  return (
    <main className={styles.page} data-leaving={leaving || undefined}>
      <div className={styles.brand}>
        <Logo />
      </div>

      {chosen === null ? (
        <div className={styles.stage}>
          <h1 className={styles.title}>{t.auth.login.who}</h1>
          <p className={styles.lead}>{ended ? t.auth.login.sessionEnded : t.auth.login.whoLead}</p>
          {forDevice}
          <ul className={styles.grid} data-manage={manage || undefined}>
            {accounts.map((a, i) => (
              <li key={a.account_id} style={{ '--i': i, '--hue': a.color ?? '#8a8a90' } as CSSProperties}>
                <button className={styles.tile} onClick={() => (manage ? undefined : choose(a.account_id))} aria-label={a.display_name}>
                  <span className={styles.avatar} style={vt(a.account_id)}>
                    {a.display_name[0]}
                  </span>
                  <span className={styles.name}>{a.display_name}</span>
                  <span className={styles.role}>{!a.role || a.role === 'adult' ? ' ' : roleLabel[a.role]}</span>
                </button>
                {manage && (
                  <button
                    className={styles.forget}
                    onClick={() => authApi.forget(a.account_id).then(load).catch(fail)}
                    aria-label={t.auth.login.forget(a.display_name)}
                  >
                    <X size={16} />
                  </button>
                )}
              </li>
            ))}
            <li style={{ '--i': accounts.length } as CSSProperties}>
              <button className={`${styles.tile} ${styles.other}`} onClick={() => choose('other')} aria-label={t.auth.login.other}>
                <span className={styles.avatar} style={vt('other')}>
                  <Plus size={40} strokeWidth={1.5} aria-hidden="true" />
                </span>
                <span className={styles.name}>{t.auth.login.other}</span>
                <span className={styles.role}> </span>
              </button>
            </li>
          </ul>
          {accounts.length > 0 && (
            <button className={styles.manage} aria-pressed={manage} onClick={() => setManage((v) => !v)}>
              {manage ? t.common.done : t.auth.login.manage}
            </button>
          )}
        </div>
      ) : (
        <div className={styles.unlock} style={{ '--hue': account?.color ?? '#8a8a90' } as CSSProperties}>
          <div className={styles.who}>
            <span className={`${styles.avatar} ${styles.big}`} data-other={account ? undefined : ''} style={vt(account?.account_id ?? 'other')}>
              {account ? account.display_name[0] : <UserRound size={72} strokeWidth={1.3} aria-hidden="true" />}
            </span>
            <h1 className={styles.whoName}>{account ? account.display_name : first ? t.auth.login.welcome : t.auth.login.other}</h1>
            <p className={styles.whoMail}>
              {account ? (account.role ? roleLabel[account.role] : '') : first ? t.auth.login.welcomeLead(serverName || t.auth.login.thisServer) : t.auth.login.otherHint}
            </p>
            {accounts.length > 0 && (
              <button className={styles.back} onClick={() => choose(null)}>
                <ArrowLeft size={16} aria-hidden="true" />
                {account ? t.auth.login.notMe : t.auth.login.deviceAccounts}
              </button>
            )}
          </div>

          <span className={styles.divider} aria-hidden="true" />

          <div className={styles.secret}>
            {challenge ? (
              <>
                <h2 className={styles.secretTitle}>{t.auth.secondFactor.title}</h2>
                <SecondFactorForm
                  challenge={challenge}
                  onSignedIn={enter}
                  onExpired={(text) => {
                    // Back to the password, saying why.
                    setChallenge(null)
                    setMessage(text)
                    setError(Date.now())
                  }}
                />
              </>
            ) : quick ? (
              <>
                <h2 className={styles.secretTitle}>{t.auth.login.quickCode}</h2>
                {forDevice}
                {ended && <p className={styles.notice}>{t.auth.login.sessionEnded}</p>}
                <Digicode error={error} onSubmit={(c) => attempt(authApi.unlock(account.account_id, 'quick_code', c))} />
                <p className={styles.hint} data-wrong={error ? '' : undefined}>
                  {message || t.auth.login.quickCodeHint}
                </p>
                <button className={styles.alt} onClick={() => setUsePassword(true)}>
                  <KeyRound size={15} aria-hidden="true" />
                  {t.auth.login.usePassword}
                </button>
              </>
            ) : (
              <>
                <h2 className={styles.secretTitle}>{account ? t.auth.login.hello(account.display_name) : t.auth.login.signIn}</h2>
                {forDevice}
                {ended && !locked && <p className={styles.notice}>{t.auth.login.sessionEnded}</p>}
                {locked && <p className={styles.notice}>{t.auth.errors.quickCodeLocked}</p>}
                <PasswordForm
                  withEmail={!account}
                  error={error}
                  onSubmit={(email, password) =>
                    attempt(account ? authApi.unlock(account.account_id, 'password', password) : authApi.login(email.trim(), password))
                  }
                />
                <p className={styles.hint} data-wrong={error ? '' : undefined}>
                  {(!locked && message) || ' '}
                </p>
                <Link to="/mot-de-passe" className={styles.alt}>
                  {t.auth.login.forgot}
                </Link>
              </>
            )}
          </div>
        </div>
      )}
    </main>
  )
}

/** First start: no account exists yet; this one becomes the server's administrator. */
function FirstRun({ onDone, serverName }: { onDone: () => void; serverName: string }) {
  const tf = t.auth.firstRun
  usePageTitle(tf.pageTitle)
  const locale = useLocale()
  return (
    <NewAccount
      withCode
      defaultServer={serverName}
      welcome={tf.welcome}
      lead={tf.lead}
      title={tf.title}
      top={
        <div className={styles.language}>
          <Segmented label={tf.language} value={locale} onChange={setLocale} options={LOCALES.map((id) => ({ id, label: localeNames[id], lang: id }))} />
        </div>
      }
      submitLabel={tf.create}
      busyLabel={tf.creating}
      footnote={tf.homeOnly}
      submit={(v) =>
        authApi
          .setup({ setup_token: v.code, display_name: v.name, email: v.email, password: v.password, color: v.color, locale: getLocale(), ...(v.server ? { server_name: v.server } : {}) })
          // The language chosen here is the server's too (frontend.md §3.8): new accounts and the login screen.
          .then(() => saveServerLocale(getLocale()).catch(() => undefined))
          .then(onDone)
      }
    />
  )
}

/* ---------- Demo (no server) ---------- */

function DemoLogin() {
  const navigate = useNavigate()
  const { members } = useHousehold()
  const { remembered } = useDevice()
  const accounts = remembered.map((id) => members.find((m) => m.id === id)).filter((m): m is Member => !!m)
  const [chosen, setChosen] = useState<string | null>(accounts.length ? null : 'other')
  const [usePassword, setUsePassword] = useState(false)
  const [error, setError] = useState(0)
  // Quick-code attempts: after 5, the server asks for the password (quick_code_locked).
  const [tries, setTries] = useState(0)
  const locked = tries >= 5
  const [manage, setManage] = useState(false)
  const [leaving, setLeaving] = useState(false)

  const account = chosen && chosen !== 'other' ? members.find((m) => m.id === chosen) : undefined

  const choose = (id: string | null) =>
    transition(() => {
      setChosen(id)
      setUsePassword(false)
      setError(0)
      setTries(0)
    })

  const enter = (m: Member) => {
    setLeaving(true)
    signIn(m.id)
    window.setTimeout(() => navigate(afterSignIn(), { viewTransition: true }), 450)
  }
  const fail = () => setError(Date.now())

  return (
    <main className={styles.page} data-leaving={leaving || undefined}>
      <div className={styles.brand}>
        <Logo />
      </div>

      {chosen === null ? (
        /* ---------- Accounts on this device ---------- */
        <div className={styles.stage}>
          <h1 className={styles.title}>{t.auth.login.who}</h1>
          <p className={styles.lead}>{t.auth.login.whoLead}</p>
          <ul className={styles.grid} data-manage={manage || undefined}>
            {accounts.map((m, i) => (
              <li key={m.id} style={{ '--i': i, '--hue': m.hue } as CSSProperties}>
                <button className={styles.tile} onClick={() => (manage ? undefined : choose(m.id))} aria-label={m.name}>
                  <span className={styles.avatar} style={vt(m.id)}>
                    {m.name[0]}
                  </span>
                  <span className={styles.name}>{m.name}</span>
                  <span className={styles.role}>{m.role === 'adult' ? ' ' : roleLabel[m.role]}</span>
                </button>
                {manage && (
                  <button className={styles.forget} onClick={() => forgetOnDevice(m.id)} aria-label={t.auth.login.forget(m.name)}>
                    <X size={16} />
                  </button>
                )}
              </li>
            ))}
            <li style={{ '--i': accounts.length } as CSSProperties}>
              <button className={`${styles.tile} ${styles.other}`} onClick={() => choose('other')}>
                <span className={styles.avatar} style={vt('other')}>
                  <Plus size={40} strokeWidth={1.5} aria-hidden="true" />
                </span>
                <span className={styles.name}>{t.auth.login.other}</span>
                <span className={styles.role}> </span>
              </button>
            </li>
          </ul>
          {accounts.length > 0 && (
            <button className={styles.manage} aria-pressed={manage} onClick={() => setManage((v) => !v)}>
              {manage ? t.common.done : t.auth.login.manage}
            </button>
          )}
        </div>
      ) : (
        /* ---------- Unlock: the avatar on one side, the code on the other ---------- */
        <div className={styles.unlock} style={{ '--hue': account?.hue ?? '#8a8a90' } as CSSProperties}>
          <div className={styles.who}>
            <span className={`${styles.avatar} ${styles.big}`} data-other={account ? undefined : ''} style={vt(account?.id ?? 'other')}>
              {account ? account.name[0] : <UserRound size={72} strokeWidth={1.3} aria-hidden="true" />}
            </span>
            <h1 className={styles.whoName}>{account ? account.name : t.auth.login.other}</h1>
            <p className={styles.whoMail}>{account ? account.email : t.auth.login.otherHintDemo}</p>
            {accounts.length > 0 && (
              <button className={styles.back} onClick={() => choose(null)}>
                <ArrowLeft size={16} aria-hidden="true" />
                {account ? t.auth.login.notMe : t.auth.login.deviceAccounts}
              </button>
            )}
          </div>

          <span className={styles.divider} aria-hidden="true" />

          <div className={styles.secret}>
            {account && account.pin && account.quickCodeAllowed && !usePassword && !locked ? (
              <>
                <h2 className={styles.secretTitle}>{t.auth.login.quickCode}</h2>
                <Digicode
                  error={error}
                  onSubmit={(c) => {
                    if (c === DEMO_PIN) return enter(account)
                    setTries((n) => n + 1)
                    fail()
                  }}
                />
                <p className={styles.hint} data-wrong={error ? '' : undefined}>
                  {error ? t.auth.login.wrongCode(5 - tries) : t.auth.login.demoPin(DEMO_PIN)}
                </p>
                <button className={styles.alt} onClick={() => setUsePassword(true)}>
                  <KeyRound size={15} aria-hidden="true" />
                  {t.auth.login.usePassword}
                </button>
              </>
            ) : (
              <>
                <h2 className={styles.secretTitle}>{account ? t.auth.login.hello(account.name) : t.auth.login.signIn}</h2>
                {locked && <p className={styles.notice}>{t.auth.errors.quickCodeLocked}</p>}
                <PasswordForm
                  withEmail={!account}
                  error={error}
                  onSubmit={(email, password) => {
                    const m = account ?? members.find((x) => x.email.toLowerCase() === email.trim().toLowerCase())
                    if (m && password === DEMO_PASSWORD) enter(m)
                    else fail()
                  }}
                />
                <p className={styles.hint} data-wrong={error ? '' : undefined}>
                  {error ? t.auth.errors.invalidCredentials : t.auth.login.demoPassword(DEMO_PASSWORD)}
                </p>
              </>
            )}
          </div>
        </div>
      )}
    </main>
  )
}
