import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Users } from 'lucide-react'
import { Button } from '../../design/primitives/Button'
import { ApiError } from '../../lib/api'
import { usePageTitle } from '../../lib/title'
import { clock, expectedMs, hold, join, roomPath } from './together'
import { togetherText } from './text'
import styles from './Together.module.css'

/** /ensemble/:code joins at once; /ensemble asks for the code. Then the player, where the room is. */
export function JoinPage() {
  const d = togetherText()
  usePageTitle(d.join.title)
  const { code: fromLink } = useParams()
  const navigate = useNavigate()
  const [code, setCode] = useState(fromLink ?? '')
  const [state, setState] = useState<{ busy: boolean; error?: string }>({ busy: !!fromLink })
  const tried = useRef(false)

  const go = (c: string) => {
    setState({ busy: true })
    join(c).then(
      (r) => {
        hold({ room: r.room.id, item: r.room.media.item_id })
        navigate(roomPath(r.room.media, expectedMs(r.room, clock.now()) / 1000), { replace: true })
      },
      (e: unknown) => {
        const code = e instanceof ApiError ? e.code : ''
        const error =
          code === 'not_found'
            ? d.join.notFound
            : code === 'room_full'
              ? d.join.full
              : code === 'rate_limited'
                ? d.join.rate
                : code === 'module_disabled'
                  ? d.off
                  : d.join.failed
        setState({ busy: false, error })
      },
    )
  }

  useEffect(() => {
    if (fromLink && !tried.current) {
      tried.current = true
      go(fromLink)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fromLink])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (code.trim()) go(code.trim())
  }
  return (
    <section className={styles.page} aria-labelledby="together-join-title">
      <h1 id="together-join-title" className={styles.title}>{d.join.title}</h1>
      <p className={styles.quiet}>{state.busy ? d.join.joining : d.join.lead}</p>
      <form className={styles.form} onSubmit={submit}>
        <label className={styles.field}>
          {d.join.label}
          <input
            id="together-code"
            className={styles.input}
            value={code}
            onChange={(e) => setCode(e.target.value)}
            maxLength={8}
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            required
          />
        </label>
        <Button type="submit" busy={state.busy} icon={<Users size={16} aria-hidden="true" />}>
          {d.join.submit}
        </Button>
      </form>
      {state.error && (
        <p className={styles.error} role="alert">
          {state.error}
        </p>
      )}
    </section>
  )
}
