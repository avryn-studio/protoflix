import { useState } from 'react'
import type { FormEvent } from 'react'
import { myRequestsResource, requestSearchResource, requestTitleResource, requestsApi } from '../../api/resources/requests'
import type { RequestTitle, RequestTitleDetail } from '../../api/resources/requests'
import { invalidate, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Field, Select, TextInput } from '../../design/primitives/Field'
import { Skeleton } from '../../design/primitives/Skeleton'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import styles from './Requests.module.css'
import { NOTE_MAX, requestError, words } from './words'

const WHOLE = 'all' // i18n-ignore: a choice's value

/** What can still be asked of a title: '' when nothing can. */
function firstFree(d: RequestTitleDetail): string {
  const open = (season: number | null) => !d.asked.some((a) => a.season === season && a.state !== 'refused')
  if (!d.item_id && open(null)) return WHOLE
  const s = d.seasons.find((x) => x.number > 0 && !x.here && open(x.number))
  return s ? String(s.number) : ''
}

/** Asking for a title: which season, and a note. */
export function AskDialog({ title, onClose }: { title: RequestTitle; onClose: () => void }) {
  const tx = words().dialog
  const snap = useResource(requestTitleResource, title.id)
  const [busy, setBusy] = useState(false)
  const [dirty, setDirty] = useState(false)
  return (
    <Dialog labelledBy="ask-title" onClose={() => !busy && onClose()} dismissable={!busy && !dirty}>
      {snap.data ? (
        <AskForm d={snap.data} busy={busy} setBusy={setBusy} setDirty={setDirty} onClose={onClose} />
      ) : (
        <div className={styles.form} aria-busy={snap.status !== 'error'}>
          <h2 id="ask-title">{tx.title(title.title)}</h2>
          {snap.status === 'error' ? (
            <p role="alert" className={styles.error}>
              {requestError(snap.error)}
            </p>
          ) : (
            <Skeleton shape="line" width="100%" count={3} />
          )}
          <footer>
            <Button type="button" variant="secondary" size="md" onClick={onClose}>
              {t.common.cancel}
            </Button>
          </footer>
        </div>
      )}
    </Dialog>
  )
}

function AskForm({ d, busy, setBusy, setDirty, onClose }: { d: RequestTitleDetail; busy: boolean; setBusy: (b: boolean) => void; setDirty: (b: boolean) => void; onClose: () => void }) {
  const w = words()
  const tx = w.dialog
  const [what, setWhat] = useState(() => firstFree(d))
  const [number, setNumber] = useState('')
  const [note, setNote] = useState('')
  const [error, setError] = useState('')
  // A source that lists no seasons: the number is typed.
  const typed = d.kind === 'series' && d.seasons.length === 0
  const chosen = d.kind === 'movie' ? true : typed ? !(d.item_id && number === '') : what !== ''
  const asked = (season: number | null) => d.asked.some((a) => a.season === season && a.state !== 'refused')

  const send = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || !chosen) return
    setBusy(true)
    setError('')
    const pick = d.kind === 'movie' ? '' : typed ? number : what === WHOLE ? '' : what
    try {
      await requestsApi.ask({ title_id: d.id, note, ...(pick !== '' && { season: Number(pick) }) })
      invalidate(myRequestsResource)
      invalidate(requestSearchResource)
      invalidate(requestTitleResource)
      toast(tx.sent(d.title))
      onClose()
    } catch (err) {
      setError(requestError(err))
      setBusy(false)
    }
  }

  return (
    <form className={styles.form} onSubmit={send}>
      <h2 id="ask-title">{tx.title(d.title)}</h2>
      <p className={styles.text}>{tx.text}</p>
      {d.kind === 'series' && !typed && (
        <Field label={tx.what} hint={tx.whatHint}>
          <Select value={what} onChange={(e) => setWhat(e.target.value)}>
            <option value={WHOLE} disabled={!!d.item_id || asked(null)}>
              {asked(null) ? tx.seasonAsked(w.wholeSeries) : d.item_id ? tx.seasonHere(w.wholeSeries) : w.wholeSeries}
            </option>
            {d.seasons.map((s) => {
              const name = w.season(s.number)
              return (
                <option key={s.number} value={String(s.number)} disabled={s.here || asked(s.number)}>
                  {s.here ? tx.seasonHere(name) : asked(s.number) ? tx.seasonAsked(name) : [name, s.year ?? '', s.episodes ? tx.episodes(s.episodes) : ''].filter(Boolean).join(' · ')}
                </option>
              )
            })}
          </Select>
        </Field>
      )}
      {typed && (
        <Field label={tx.seasonNumber} hint={tx.seasonNumberHint}>
          <TextInput type="number" inputMode="numeric" min={0} max={999} value={number} onChange={(e) => setNumber(e.target.value)} />
        </Field>
      )}
      <Field label={tx.note} hint={note.length > NOTE_MAX - 60 ? tx.left(NOTE_MAX - note.length) : undefined}>
        <textarea
          className={styles.note}
          value={note}
          onChange={(e) => {
            setNote(e.target.value)
            setDirty(e.target.value !== '')
          }}
          placeholder={tx.notePlaceholder}
          rows={3}
          maxLength={NOTE_MAX}
        />
      </Field>
      {!chosen && !typed && <p className={styles.text}>{tx.nothing}</p>}
      {error && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      <footer>
        <Button type="button" variant="secondary" size="md" onClick={onClose} disabled={busy}>
          {t.common.cancel}
        </Button>
        <Button type="submit" variant="contrast" size="md" busy={busy} disabled={!chosen}>
          {tx.send}
        </Button>
      </footer>
    </form>
  )
}
