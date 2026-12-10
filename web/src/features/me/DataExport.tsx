import { Download, FileArchive, RotateCw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { errorText } from '../../api/errors'
import { ApiError } from '../../lib/api'
import { exportApi } from '../../lib/accounts'
import type { ExportState } from '../../lib/accounts'
import { formatBytes, formatDate, t } from '../../i18n'
import styles from './Me.module.css'
import own from './DataExport.module.css'

/** While the archive is being made, how often the page asks where it stands. */
const POLL_MS = 2000

/** The server's refusals here, said for a person. */
const say = (e: unknown) => {
  const td = t.account.dataExport
  if (e instanceof ApiError && e.code === 'invalid_credentials') return td.passwordWrong
  if (e instanceof ApiError && e.code === 'export_busy') return td.busy
  return errorText(e, 'accounts')
}

const when = (iso: string) => formatDate(iso, { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' })

/**
 * « Mon compte › Vos données » (audit V1, 7.6): a copy of what the server keeps
 * on the account and of its private space, as a ZIP. Asked with the password,
 * made in the background, kept seven days; asking again replaces it.
 */
export function DataExport() {
  const td = t.account.dataExport
  const [state, setState] = useState<ExportState | null>(null)
  const [asking, setAsking] = useState(false)
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(() => {
    exportApi
      .status()
      .then(setState)
      .catch(() => setState((s) => s ?? { state: 'none' }))
  }, [])
  useEffect(load, [load])

  // Followed while it is being made: the link appears by itself.
  const preparing = state?.state === 'preparing'
  useEffect(() => {
    if (!preparing) return
    const timer = window.setInterval(load, POLL_MS)
    return () => window.clearInterval(timer)
  }, [preparing, load])

  const reset = () => {
    setAsking(false)
    setPassword('')
    setError('')
  }
  const start = (e: FormEvent) => {
    e.preventDefault()
    if (!password || busy) return
    setBusy(true)
    setError('')
    exportApi
      .start(password)
      .then((s) => {
        reset()
        setState(s)
      })
      .catch((err) => setError(say(err)))
      .finally(() => setBusy(false))
  }

  if (!state) return null
  const ready = state.state === 'ready' && state.expires_at
  const again = ready || state.state === 'failed'
  const AskIcon = again ? RotateCw : Download

  return (
    <div className={own.wrap}>
      {preparing && (
        <p className={own.state} role="status">
          <span className={own.dot} aria-hidden="true" />
          {td.preparing}
        </p>
      )}

      {ready && (
        <div className={own.ready}>
          <FileArchive size={18} strokeWidth={1.7} aria-hidden="true" />
          <span className={own.readyText}>
            <span className={own.readyTitle}>{td.ready(formatBytes(state.size ?? 0))}</span>
            <span className={styles.fieldHint}>{td.expires(when(state.expires_at!))}</span>
          </span>
          {/* Same origin, the session's cookie: the server sends it as an attachment. */}
          <a className={styles.pill} href={exportApi.archiveUrl} download>
            <Download size={14} aria-hidden="true" />
            {td.download}
          </a>
        </div>
      )}

      {state.state === 'failed' && (
        <p className={styles.formError} role="alert">
          {state.reason === 'no_room' ? td.failedRoom : td.failed}
        </p>
      )}

      {!preparing &&
        (asking ? (
          <form className={own.form} onSubmit={start}>
            <p className={own.ask}>{td.askPassword}</p>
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
            <button type="submit" className={styles.pill} disabled={!password || busy}>
              {busy ? td.checking : td.prepare}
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
        ) : (
          <div>
            <button className={styles.ghost} onClick={() => setAsking(true)}>
              <AskIcon size={14} aria-hidden="true" />
              {again ? td.again : td.ask}
            </button>
          </div>
        ))}
    </div>
  )
}
