import { AtSign, Grip, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { Field, TextInput } from '../../design/primitives/Field'
import { meApi } from '../../lib/accounts'
import type { Member } from '../../lib/household'
import { t } from '../../i18n'
import { SecondFactorSettings } from './SecondFactor'
import { Entry } from './accountParts'
import styles from './Account.module.css'

const MIN_PASSWORD = 8

/** Changing the password: current one, new one, and the server's verdict. */
function PasswordChange({ onDone, onCancel }: { onDone: () => void; onCancel: () => void }) {
  const tw = t.account.password
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <form
      className={styles.form}
      onSubmit={(e) => {
        e.preventDefault()
        if (busy || !current || next.length < MIN_PASSWORD) return
        setBusy(true)
        setError('')
        meApi
          .password(current, next)
          .then(onDone)
          .catch((err) => setError(errorText(err, 'accounts')))
          .finally(() => setBusy(false))
      }}
    >
      <div className={styles.fields}>
        <Field label={tw.current}>
          <TextInput type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} autoFocus />
        </Field>
        <Field label={tw.new} hint={t.account.page.passwordRule}>
          <TextInput type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
        </Field>
      </div>
      {error && (
        <p className={styles.formError} role="alert">
          {error}
        </p>
      )}
      <div className={styles.buttons}>
        <Button type="submit" variant="contrast" busy={busy} disabled={!current || next.length < MIN_PASSWORD}>
          {busy ? t.common.saving : t.common.save}
        </Button>
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t.common.cancel}
        </Button>
      </div>
    </form>
  )
}

/** The four digits: typed in one field, seen as four places. */
function QuickCodeForm({ onSave, onCancel }: { onSave: (code: string) => void; onCancel: () => void }) {
  const [code, setCode] = useState('')
  return (
    <form
      className={styles.form}
      onSubmit={(e) => {
        e.preventDefault()
        if (code.length === 4) onSave(code)
      }}
    >
      <input
        className={styles.code}
        inputMode="numeric"
        autoComplete="off"
        autoFocus
        maxLength={4}
        value={code}
        onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 4))}
        aria-label={t.account.quickCode.newCode}
        placeholder="••••"
      />
      <div className={styles.buttons}>
        <Button type="submit" variant="contrast" disabled={code.length !== 4}>
          {t.common.save}
        </Button>
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t.common.cancel}
        </Button>
      </div>
    </form>
  )
}

type Props = {
  me: Member
  server: boolean
  /** Undefined on a server that does not know the double authentication (ADR 0060). */
  secondFactor?: boolean
  onQuickCode: (code: string | null) => void
  onPasswordChanged: () => void
}

/** The ways into this account, from the one everyone has to the ones that are added. */
export function SignInSection({ me, server, secondFactor, onQuickCode, onPasswordChanged }: Props) {
  const tp = t.account.page
  const tq = t.account.quickCode
  const [open, setOpen] = useState<'password' | 'code' | null>(null)
  const [changed, setChanged] = useState(false)
  const close = () => setOpen(null)
  return (
    <div className={styles.entries}>
      <Entry icon={AtSign} title={t.auth.email} hint={me.email} i={0} />
      <Entry
        icon={KeyRound}
        title={t.auth.password}
        hint={changed ? tp.passwordChanged : server ? tp.passwordHint : tp.passwordDemoAge}
        i={1}
        action={
          open !== 'password' && (
            <Button variant="secondary" onClick={() => setOpen('password')}>
              {tp.change}
            </Button>
          )
        }
      >
        {open === 'password' &&
          (server ? (
            <PasswordChange
              onCancel={close}
              onDone={() => {
                close()
                setChanged(true)
                onPasswordChanged()
              }}
            />
          ) : (
            <p className={styles.hint}>{tp.passwordDemo}</p>
          ))}
      </Entry>
      {/* Tied to this device; greyed out when the administrator has not allowed it. */}
      <Entry
        icon={Grip}
        title={tp.quickCode}
        state={me.quickCodeAllowed ? (me.pin ? tq.on : tq.off) : tq.notAllowed}
        on={me.quickCodeAllowed && me.pin}
        hint={me.quickCodeAllowed ? tp.quickCodeHint : tp.quickCodeOff}
        i={2}
        action={
          me.quickCodeAllowed &&
          open !== 'code' && (
            <>
              {me.pin && (
                <Button variant="ghost" onClick={() => onQuickCode(null)}>
                  {t.common.remove}
                </Button>
              )}
              <Button variant="secondary" onClick={() => setOpen('code')}>
                {me.pin ? t.common.edit : tq.set}
              </Button>
            </>
          )
        }
      >
        {open === 'code' && (
          <QuickCodeForm
            onCancel={close}
            onSave={(code) => {
              onQuickCode(code)
              close()
            }}
          />
        )}
      </Entry>
      {secondFactor !== undefined && <SecondFactorSettings on={secondFactor} />}
    </div>
  )
}
