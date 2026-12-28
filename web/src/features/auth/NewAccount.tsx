import { UserRound } from 'lucide-react'
import { useRef, useState } from 'react'
import type { ChangeEvent, CSSProperties, FormEvent, ReactNode } from 'react'
import { Logo } from '../../components/layout/Logo'
import { t } from '../../i18n'
import { hues } from '../../lib/household'
import { refusedField, why } from './authErrors'
import type { AccountField } from './authErrors'
import { PasswordInput } from './PasswordInput'
import styles from './Login.module.css'

export type NewAccountValues = { code: string; name: string; email: string; password: string; color: string; server: string }

/**
 * Creating an account, on the first run (the administrator) as on an invitation (anyone
 * else): the same screen, so that both read alike. The avatar and its colour on one side,
 * the fields on the other; what is wrong said under its field, the cursor brought there.
 */
export function NewAccount({
  welcome,
  lead,
  title,
  top,
  aside,
  withCode,
  initialName = '',
  defaultServer,
  submitLabel,
  busyLabel,
  footnote,
  submit,
}: {
  /** Beside the avatar: who is welcomed, and why this account. */
  welcome: string
  lead: string
  /** Above the fields. */
  title: string
  /** Under the title, before the fields (the server's language on the first run). */
  top?: ReactNode
  /** Under the lead, beside the avatar (the administrator's word on an invitation). */
  aside?: ReactNode
  /** The setup code the server wrote on its machine (first run). */
  withCode?: boolean
  initialName?: string
  /** The name the server gives itself, « ProtoFlix (machine) »: proposed on the first run. */
  defaultServer?: string
  submitLabel: string
  busyLabel: string
  footnote: string
  /** Creates the account; a refusal is thrown, and said under its field. */
  submit: (v: NewAccountValues) => Promise<unknown>
}) {
  const tf = t.auth.firstRun
  const [code, setCode] = useState('')
  // The server's name, asked on the first run only: the one it gives itself until changed. Left as is,
  // none is saved, and the name keeps following the machine's.
  const proposed = defaultServer || 'ProtoFlix' // i18n-ignore: the product's name, the default
  const [server, setServer] = useState(proposed)
  const [name, setName] = useState(initialName)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [hue, setHue] = useState(hues[5])
  // What is wrong after a try: under one field, or (field null) for the whole form.
  const [wrong, setWrong] = useState<{ field: AccountField | null; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const refs = {
    code: useRef<HTMLInputElement>(null),
    server: useRef<HTMLInputElement>(null),
    name: useRef<HTMLInputElement>(null),
    email: useRef<HTMLInputElement>(null),
    password: useRef<HTMLInputElement>(null),
    confirm: useRef<HTMLInputElement>(null),
  }
  const short = password.length > 0 && password.length < 8
  // Said once the confirmation is as long as the password: not while it is still being typed.
  const mismatch = confirm.length >= password.length && confirm.length > 0 && confirm !== password

  /** The first thing missing, in the order of the form; null when all is there. */
  const missing = (): { field: AccountField; text: string } | null => {
    if (withCode && !code.trim()) return { field: 'code', text: tf.missingCode }
    if (!name.trim()) return { field: 'name', text: tf.missingName }
    if (!email.trim()) return { field: 'email', text: tf.missingEmail }
    if (refs.email.current && !refs.email.current.validity.valid) return { field: 'email', text: tf.badEmail }
    if (password.length < 8) return { field: 'password', text: tf.short }
    if (confirm !== password) return { field: 'confirm', text: tf.mismatch }
    return null
  }

  const point = (w: { field: AccountField | null; text: string }) => {
    setWrong(w)
    if (w.field) refs[w.field].current?.focus()
  }

  const send = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    const gap = missing()
    if (gap) return point(gap)
    setBusy(true)
    setWrong(null)
    submit({ code: code.trim(), name: name.trim(), email: email.trim(), password, color: hue, server: server.trim() === proposed ? '' : server.trim() }).catch((err) => {
      setBusy(false)
      point({ field: refusedField(err), text: why(err) })
    })
  }

  /** A field's message: the one pointed at after a try, else what is plain while typing. */
  const said = (f: AccountField) =>
    wrong?.field === f ? wrong.text : f === 'password' && short ? tf.short : f === 'confirm' && mismatch ? tf.mismatch : ''
  /** Typing in a field clears what was said about it. */
  const typed = (f: AccountField, set: (v: string) => void) => (e: ChangeEvent<HTMLInputElement>) => {
    set(e.target.value)
    if (wrong?.field === f) setWrong(null)
  }
  const field = (f: AccountField) => {
    const text = said(f)
    return {
      ref: refs[f],
      'aria-invalid': text ? true : undefined,
      'aria-describedby': text ? `account-${f}-wrong` : f === 'code' ? 'account-code-where' : f === 'server' ? 'account-server-hint' : undefined,
    }
  }
  const note = (f: AccountField) => {
    const text = said(f)
    return text ? (
      <span id={`account-${f}-wrong`} className={styles.fieldWrong}>
        {text}
      </span>
    ) : null
  }
  const general = wrong && !wrong.field ? wrong.text : ''

  return (
    <main className={styles.page}>
      <div className={styles.brand}>
        <Logo />
      </div>
      <div className={`${styles.unlock} ${styles.setup}`} style={{ '--hue': hue } as CSSProperties}>
        <div className={styles.who}>
          <span className={`${styles.avatar} ${styles.big}`}>{name.trim()[0]?.toUpperCase() ?? <UserRound size={72} strokeWidth={1.3} aria-hidden="true" />}</span>
          <h1 className={styles.whoName}>{welcome}</h1>
          <p className={styles.whoMail}>{lead}</p>
          {aside}
          <div className={styles.swatches} role="radiogroup" aria-label={tf.color}>
            {hues.map((h) => (
              <button
                key={h}
                type="button"
                role="radio"
                aria-checked={h === hue}
                aria-label={t.auth.color(h)}
                className={styles.swatch}
                style={{ '--hue': h } as CSSProperties}
                onClick={() => setHue(h)}
              />
            ))}
          </div>
        </div>
        <span className={styles.divider} aria-hidden="true" />
        <div className={styles.secret}>
          <h2 className={styles.secretTitle}>{title}</h2>
          {top}
          <form className={styles.form} onSubmit={send} noValidate>
            {withCode && (
              <>
                <label className={styles.field}>
                  <span>{tf.code}</span>
                  <input
                    {...field('code')}
                    autoFocus
                    className={styles.code}
                    autoComplete="one-time-code"
                    autoCapitalize="characters"
                    spellCheck={false}
                    maxLength={32}
                    value={code}
                    onChange={typed('code', setCode)}
                  />
                  {note('code')}
                </label>
                <div id="account-code-where" className={styles.codeWhere}>
                  <p>{tf.codeWhere}</p>
                  <code>{tf.codeCommands[0]}</code>
                  <p>{tf.codeOr}</p>
                  <code>{tf.codeCommands[1]}</code>
                  <p>{tf.codeOrWindows}</p>
                  <code>{tf.codeCommands[2]}</code>
                  <p>{tf.codeRenewed}</p>
                </div>
                <label className={styles.field}>
                  <span>{tf.serverName}</span>
                  <input {...field('server')} maxLength={60} autoComplete="off" spellCheck={false} value={server} onChange={typed('server', setServer)} />
                  {note('server') ?? (
                    <span id="account-server-hint" className={styles.fieldHint}>
                      {tf.serverNameHint}
                    </span>
                  )}
                </label>
              </>
            )}
            <label className={styles.field}>
              <span>{tf.name}</span>
              <input {...field('name')} autoFocus={!withCode} maxLength={64} autoComplete="nickname" value={name} onChange={typed('name', setName)} />
              {note('name')}
            </label>
            <label className={styles.field}>
              <span>{t.auth.email}</span>
              <input {...field('email')} type="email" autoComplete="username" value={email} onChange={typed('email', setEmail)} />
              {note('email')}
            </label>
            <label className={styles.field}>
              <span>{tf.password}</span>
              <PasswordInput {...field('password')} autoComplete="new-password" value={password} onChange={typed('password', setPassword)} />
              {note('password')}
            </label>
            <label className={styles.field}>
              <span>{tf.confirm}</span>
              <PasswordInput {...field('confirm')} autoComplete="new-password" value={confirm} onChange={typed('confirm', setConfirm)} />
              {note('confirm')}
            </label>
            <button type="submit" className={styles.submit} aria-disabled={busy || undefined}>
              {busy ? busyLabel : submitLabel}
            </button>
          </form>
          <p className={styles.hint} data-wrong={general ? '' : undefined} role={general ? 'alert' : undefined}>
            {general || footnote}
          </p>
        </div>
      </div>
    </main>
  )
}
