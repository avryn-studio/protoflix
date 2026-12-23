import { Send } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties, FormEvent } from 'react'
import { errorText } from '../../api/errors'
import { advicePeopleResource } from '../../api/resources/me'
import type { AdvicePerson } from '../../api/resources/me'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Field } from '../../design/primitives/Field'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { api, ApiError } from '../../lib/api'
import styles from './AdviseTitle.module.css'

/** The server's bound (api/openapi.yaml, POST /me/advice). */
const NOTE_MAX = 280

/**
 * « Conseiller à un proche »: sends this title to another account of the server.
 * Absent when there is nobody to send it to, or for a title of the private space.
 */
export function AdviseTitle({ id, name }: { id: string; name: string }) {
  const people = useResource(advicePeopleResource, id).data ?? []
  const [open, setOpen] = useState(false)
  if (people.length === 0) return null
  return (
    <>
      <IconButton size="lg" label={t.title.advise.button} onClick={() => setOpen(true)}>
        <Send size={19} strokeWidth={1.9} aria-hidden="true" />
      </IconButton>
      {open && <AdviseDialog id={id} name={name} people={people} onClose={() => setOpen(false)} />}
    </>
  )
}

function AdviseDialog({ id, name, people, onClose }: { id: string; name: string; people: AdvicePerson[]; onClose: () => void }) {
  const tx = t.title.advise
  const [to, setTo] = useState(people.length === 1 ? people[0].id : '')
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const send = async (e: FormEvent) => {
    e.preventDefault()
    const who = people.find((p) => p.id === to)
    if (!who || busy) return
    setBusy(true)
    setError('')
    try {
      await api<void>('/api/v1/me/advice', { method: 'POST', body: { item_id: id, to, note } })
      // The same words whatever the other account may see: the server does not say.
      toast(tx.sent(name, who.display_name))
      onClose()
    } catch (err) {
      setError(err instanceof ApiError && err.status === 429 ? tx.tooMany : errorText(err, 'general'))
      setBusy(false)
    }
  }

  return (
    // A note under way is not lost to a stray press beside the dialog.
    <Dialog labelledBy="advise-title" onClose={() => !busy && onClose()} dismissable={!busy && !note}>
      <form className={styles.form} onSubmit={send}>
        <h2 id="advise-title">{tx.title(name)}</h2>
        <p className={styles.text}>{tx.text}</p>
        <fieldset className={styles.people}>
          <legend>{tx.to}</legend>
          {people.map((p) => (
            <label key={p.id} className={styles.person} style={{ '--hue': p.color } as CSSProperties}>
              <input type="radio" name="advise-to" value={p.id} checked={to === p.id} onChange={() => setTo(p.id)} />
              <span className={styles.avatar} aria-hidden="true">
                {[...p.display_name][0]}
              </span>
              <span className={styles.name}>{p.display_name}</span>
            </label>
          ))}
        </fieldset>
        <Field label={tx.note} hint={note.length > NOTE_MAX - 60 ? tx.left(NOTE_MAX - note.length) : undefined}>
          <textarea className={styles.note} value={note} onChange={(e) => setNote(e.target.value)} placeholder={tx.placeholder} rows={3} maxLength={NOTE_MAX} />
        </Field>
        {error && (
          <p role="alert" className={styles.error}>
            {error}
          </p>
        )}
        <footer>
          <Button type="button" variant="secondary" size="md" onClick={onClose} disabled={busy}>
            {t.common.cancel}
          </Button>
          <Button type="submit" variant="contrast" size="md" busy={busy} disabled={!to}>
            {tx.send}
          </Button>
        </footer>
      </form>
    </Dialog>
  )
}
