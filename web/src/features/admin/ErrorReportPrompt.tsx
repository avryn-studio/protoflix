import { CircleAlert, Copy, Send } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useResourceIf } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { toast } from '../../design/primitives/toast'
import { loadConsoleText, t } from '../../i18n'
import styles from './ErrorReportPrompt.module.css'
import { copyText, errorReportsApi, pendingReportsResource, putOff, putOffNow, reportText, toAsk } from './errorReports'

/*
 * The window that asks, at each important error, whether to hand its report
 * to the ProtoFlix team (ADR 0053 § 2). For admins only: they consent for
 * the server. Lot 0: the report is copied, the server sends nothing.
 * « Plus tard » (or Escape) puts it off in this tab; the next notice of the
 * server (error_report.pending) or the next visit asks again.
 */
export function ErrorReportPrompt({ enabled }: { enabled: boolean }) {
  const snap = useResourceIf(enabled, pendingReportsResource)
  // « Plus tard » holds a day on this device, not just this page (putOff).
  const [later, setLater] = useState<ReadonlySet<string>>(() => putOffNow())
  const [shown, setShown] = useState(false)
  const [busy, setBusy] = useState(false)
  const [confirmAuto, setConfirmAuto] = useState(false)
  const items = toAsk(snap.data, later)
  const canSend = snap.data?.sending === 'send'
  // The console's text comes with /admin; this window may open anywhere: it fetches it, once.
  const [ready, setReady] = useState(false)
  const asking = enabled && items.length > 0
  useEffect(() => {
    if (asking) void loadConsoleText().then(() => setReady(true))
  }, [asking])
  if (!asking || !ready) return null

  const te = t.server.errors
  const tp = te.prompt
  const ids = items.map((i) => i.id)
  const text = reportText(items.map((i) => i.report))
  // An answer the server did not take: hidden on this page only, it comes back (as the message says).
  const hideHere = () => {
    setLater(new Set([...later, ...ids]))
    setShown(false)
  }
  const putOffAll = () => {
    putOff(ids)
    hideHere()
  }
  const answer = (decision: 'copied' | 'declined') =>
    errorReportsApi.answer(ids, decision).catch(() => {
      toast(tp.failed)
      hideHere()
    })
  const copy = async () => {
    if (!(await copyText(text))) {
      setShown(true)
      return toast(te.copyRefused)
    }
    toast(te.copied(items.length))
    setBusy(true)
    await answer('copied')
    setBusy(false)
  }
  const decline = async () => {
    setBusy(true)
    await answer('declined')
    setBusy(false)
  }
  const send = async () => {
    setBusy(true)
    try {
      const r = await errorReportsApi.send(ids)
      toast(te.sent(r.sent))
    } catch {
      toast(te.sendFailed)
      setShown(true) // the report stays there, to copy
    } finally {
      setBusy(false)
    }
  }
  // « Toujours envoyer automatiquement »: after the reminder of what leaves; this one leaves too.
  const always = async () => {
    setBusy(true)
    try {
      await errorReportsApi.setMode('auto')
      toast(te.modeSaved.auto)
      await errorReportsApi.send(ids).catch(() => toast(te.sendFailed))
    } catch {
      toast(tp.failed)
    } finally {
      setBusy(false)
      setConfirmAuto(false)
    }
  }
  const never = () => {
    setBusy(true)
    errorReportsApi
      .setMode('never')
      .then(() => toast(tp.neverDone))
      .catch(() => {
        toast(tp.failed)
        hideHere()
      })
      .finally(() => setBusy(false))
  }

  return (
    <Dialog labelledBy="error-prompt-title" onClose={putOffAll} dismissable={false} size={shown ? 'wide' : 'md'}>
      <div className={styles.box}>
        <header className={styles.head}>
          <span className={styles.icon} aria-hidden="true">
            <CircleAlert size={22} />
          </span>
          <h2 id="error-prompt-title" className={styles.title}>
            {tp.title(items.length)}
          </h2>
        </header>
        <ul className={styles.items}>
          {items.slice(0, 5).map((i) => (
            <li key={i.id}>
              <span className={styles.message}>{i.message}</span>
              {i.component && <span className={styles.component}>{i.component}</span>}
            </li>
          ))}
        </ul>
        <p className={styles.text}>{canSend ? tp.textSend : tp.text}</p>
        <button type="button" className={styles.show} aria-expanded={shown} onClick={() => setShown(!shown)}>
          {shown ? tp.hide : canSend ? tp.showSend : tp.show}
        </button>
        {shown && (
          <pre className={styles.report} tabIndex={0}>
            {text}
          </pre>
        )}
        {confirmAuto ? (
          <div className={styles.confirm}>
            <p>{te.autoConfirm}</p>
            <div className={styles.actions}>
              <Button variant="ghost" onClick={() => setConfirmAuto(false)} disabled={busy}>
                {tp.cancel}
              </Button>
              <Button variant="contrast" onClick={always} busy={busy} data-autofocus>
                {te.autoConfirmYes}
              </Button>
            </div>
          </div>
        ) : (
          <div className={styles.actions}>
            <Button variant="ghost" onClick={putOffAll} disabled={busy}>
              {tp.later}
            </Button>
            <Button variant="secondary" onClick={decline} disabled={busy}>
              {tp.decline}
            </Button>
            {canSend ? (
              <Button variant="contrast" icon={<Send size={16} aria-hidden="true" />} onClick={send} busy={busy} data-autofocus>
                {te.send(items.length)}
              </Button>
            ) : (
              <Button variant="contrast" icon={<Copy size={16} aria-hidden="true" />} onClick={copy} busy={busy} data-autofocus>
                {te.copy(items.length)}
              </Button>
            )}
          </div>
        )}
        <div className={styles.links}>
          {canSend && !confirmAuto && (
            <button type="button" className={styles.never} onClick={copy} disabled={busy}>
              {te.copyInstead}
            </button>
          )}
          {canSend && !confirmAuto && (
            <button type="button" className={styles.never} onClick={() => setConfirmAuto(true)} disabled={busy}>
              {tp.always}
            </button>
          )}
          <button type="button" className={styles.never} onClick={never} disabled={busy}>
            {tp.never}
          </button>
        </div>
      </div>
    </Dialog>
  )
}
