import { useState } from 'react'
import { Check, Copy, LogOut, Users } from 'lucide-react'
import { ApiError } from '../../lib/api'
import { leave } from './together'
import type { Together } from './useTogether'
import { togetherText } from './text'
import styles from './Together.module.css'

/** « Regarder ensemble » in the player's panel: open a room, or show who is in it. */
export function TogetherPanel({ together }: { together: Together }) {
  const d = togetherText()
  const [state, setState] = useState<{ busy: boolean; error?: string; copied?: boolean }>({ busy: false })
  const room = together.reply?.room

  if (!room) {
    const start = () => {
      setState({ busy: true })
      together.start().then(
        () => setState({ busy: false }),
        (e: unknown) => setState({ busy: false, error: e instanceof ApiError && e.code === 'module_disabled' ? d.off : d.failed }),
      )
    }
    return (
      <section className={styles.panel} aria-label={d.title}>
        <p className={styles.quiet}>{d.lead}</p>
        {state.error && <p className={styles.error}>{state.error}</p>}
        <button type="button" className={styles.button} onClick={start} disabled={state.busy}>
          <Users size={15} aria-hidden="true" />
          {state.busy ? d.opening : d.open}
        </button>
      </section>
    )
  }

  const link = `${window.location.origin}/ensemble/${room.code}`
  const copy = () => {
    void navigator.clipboard?.writeText(link).then(
      () => setState((s) => ({ ...s, copied: true })),
      () => undefined,
    )
  }
  return (
    <section className={styles.panel} aria-label={d.title}>
      <div className={styles.codeRow}>
        <div>
          <p className={styles.label}>{d.code}</p>
          <p className={styles.code} translate="no">
            {room.code}
          </p>
        </div>
        <button type="button" className={styles.button} onClick={copy}>
          {state.copied ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />}
          {state.copied ? d.copied : d.copyLink}
        </button>
      </div>
      <p className={styles.label}>{d.members}</p>
      <ul className={styles.members}>
        {room.members.map((m) => (
          <li key={m.id}>
            <span className={styles.name}>
              {m.name}
              {m.you && <span className={styles.quiet}> · {d.you}</span>}
            </span>
            {m.buffering ? <span className={styles.loading}>{d.loading}</span> : m.creator ? <span className={styles.quiet}>{d.creator}</span> : null}
          </li>
        ))}
      </ul>
      {room.waiting_for.length > 0 && <p className={styles.waiting}>{d.waiting(d.list(room.waiting_for))}</p>}
      <p className={styles.quiet}>{d.speedOff}</p>
      <button type="button" className={styles.button} onClick={leave}>
        <LogOut size={15} aria-hidden="true" />
        {d.leave}
      </button>
    </section>
  )
}
