import { CloudDownload, Sparkles } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { toast } from '../../design/primitives/toast'
import { loadConsoleText, t } from '../../i18n'
import styles from './ErrorReportPrompt.module.css'
import { Notes } from './UpdatePanel'
import { putOffUpdate, putOffUpdateNow } from './updateLater'
import { clickError, phaseOf, updatesApi, UPDATES_ANCHOR_ROUTE, useUpdates } from './updates'

/*
 * The window that offers a new version of the server to an administrator on
 * arrival, as the TV and the phone offer theirs: what it is, what changes,
 * and the install in one click. « Plus tard » holds a day on this device for
 * that version. Not on the server page, where the same panel already is.
 */
export function UpdatePrompt() {
  const u = useUpdates()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const [later, setLater] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const s = u.state === 'ok' ? u.data : null
  const version = s && s.latest && phaseOf(s) === 'available' ? s.latest.version : null
  const asking = !!version && later !== version && !putOffUpdate(version) && !pathname.startsWith('/admin/serveur')
  // The console's text comes with /admin; this window may open anywhere: it fetches it, once.
  const [ready, setReady] = useState(false)
  useEffect(() => {
    if (asking) void loadConsoleText().then(() => setReady(true))
  }, [asking])
  if (!asking || !ready || !s?.latest || !version) return null

  const tu = t.server.updates
  const putOff = () => {
    putOffUpdateNow(version)
    setLater(version)
  }
  const install = () => {
    setBusy(true)
    updatesApi
      .apply()
      .then(() => {
        setLater(version)
        // The server page follows the installation until the server is back.
        navigate(UPDATES_ANCHOR_ROUTE)
      })
      .catch((e: unknown) => toast(clickError(e, tu.errors)))
      .finally(() => setBusy(false))
  }
  const details = () => {
    setLater(version)
    navigate(UPDATES_ANCHOR_ROUTE)
  }

  return (
    <Dialog labelledBy="update-prompt-title" onClose={putOff} size="md">
      <div className={styles.box}>
        <header className={styles.head}>
          <span className={styles.icon} data-tone="info" aria-hidden="true">
            <Sparkles size={22} />
          </span>
          <h2 id="update-prompt-title" className={styles.title}>
            {tu.availableTitle(version)}
          </h2>
        </header>
        <p className={styles.text}>{s.manual_install ? tu.manualNote : tu.prompt.current(s.current_version)}</p>
        <Notes text={s.latest.notes} />
        <div className={styles.actions}>
          <Button variant="ghost" onClick={putOff} disabled={busy}>
            {tu.prompt.later}
          </Button>
          <Button variant={s.manual_install ? 'contrast' : 'secondary'} onClick={details} disabled={busy} data-autofocus={s.manual_install || undefined}>
            {tu.prompt.details}
          </Button>
          {/* Installed by hand: nothing to click here, the words say how. */}
          {!s.manual_install && (
            <Button variant="contrast" icon={<CloudDownload size={16} aria-hidden="true" />} onClick={install} busy={busy} data-autofocus>
              {tu.install}
            </Button>
          )}
        </div>
      </div>
    </Dialog>
  )
}
