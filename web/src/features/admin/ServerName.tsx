import { useState } from 'react'
import type { FormEvent } from 'react'
import { errorText } from '../../api/errors'
import { serverInfoResource } from '../../api/resources/admin'
import { at, mutate, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { TextInput } from '../../design/primitives/Field'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { saveServerName } from '../../lib/languageSettings'
import { serverNameError } from '../auth/authErrors'
import styles from './LiveServerPage.module.css'

/**
 * The server's name (revue V1 1.11): the one devices, the sign-in screen,
 * invitations and linked servers show. The server keeps it trimmed.
 */
export function ServerName() {
  const info = useResource(serverInfoResource)
  const tn = t.server.name
  const kept = info.data?.name ?? ''
  const [draft, setDraft] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  if (!info.data) return null
  const value = draft ?? kept
  const changed = value.trim() !== kept

  const save = (e: FormEvent) => {
    e.preventDefault()
    if (!changed || busy) return
    setBusy(true)
    setError('')
    mutate(() => saveServerName(value), {
      optimistic: [{ target: at(serverInfoResource), update: (c) => ({ ...(c as object), name: value.trim() }) }],
    })
      .then(() => {
        setDraft(null)
        toast(tn.saved)
      })
      .catch((err) => setError(serverNameError(err) ?? errorText(err, 'general')))
      .finally(() => setBusy(false))
  }

  return (
    <section className={styles.section} aria-labelledby="server-name">
      <header className={styles.sectionHead}>
        <h2 id="server-name">{tn.title}</h2>
        <p>{tn.hint}</p>
      </header>
      <form className={styles.nameForm} onSubmit={save}>
        {/* Named by the section's title: no second « Nom du serveur » above the field. */}
        <TextInput
          aria-labelledby="server-name"
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? 'server-name-error' : undefined}
          value={value}
          maxLength={60}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => {
            setDraft(e.target.value)
            setError('')
          }}
        />
        <Button type="submit" variant="secondary" disabled={!changed} busy={busy}>
          {tn.save}
        </Button>
      </form>
      {error && (
        <p id="server-name-error" className={styles.nameError} role="alert">
          {error}
        </p>
      )}
    </section>
  )
}
