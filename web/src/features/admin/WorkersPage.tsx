import { Check, Copy, KeyRound, Plus, Server, TriangleAlert, Unplug } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { errorText } from '../../api/errors'
import { optional } from '../../api/resources/admin'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { TextInput } from '../../design/primitives/Field'
import { toast } from '../../design/primitives/toast'
import { formatDate, formatRelative, t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { pageTitle } from '../../lib/title'
import { copyText } from './errorReports'
import styles from './WorkersPage.module.css'
import { workersApi, workersResource } from './workers'
import type { Enrolled, Worker } from './workers'
import { ConfirmActions, PageHeader } from './ui'

/*
 * Gestion › Serveur › Workers distants (ADR 0020, V2 lot 4): the machines
 * that take some of the server's work. Enrolled here by a name; the token is
 * shown once, to be copied into the worker's file; revoked with a question.
 */

export function WorkersPage() {
  const tw = t.server.workers
  const probe = optional(useResource(workersResource))
  const [enrolled, setEnrolled] = useState<Enrolled | null>(null)
  // Reached under Serveur (serveur/workers), like the guardian: the tab's title comes after the server page's.
  const title = t.shell.nav.adminPage(tw.title)
  useEffect(() => {
    const later = setTimeout(() => (document.title = pageTitle(title)))
    return () => clearTimeout(later)
  }, [title])

  return (
    <>
      <PageHeader title={tw.title} description={tw.description} />
      {probe.state === 'loading' && <p className={styles.wait}>{tw.reading}</p>}
      {probe.state === 'missing' && <p className={styles.wait}>{tw.missing}</p>}
      {probe.state === 'failed' && <p className={styles.wait}>{tw.failed}</p>}
      {probe.state === 'ok' && (
        <>
          {!probe.data.internal_api && (
            <p className={styles.notice} data-tone="warning">
              <TriangleAlert size={16} aria-hidden="true" />
              <span>{tw.noInternalApi}</span>
            </p>
          )}
          {enrolled ? <TokenOnce enrolled={enrolled} onDone={() => setEnrolled(null)} /> : <Enroll onEnrolled={setEnrolled} />}
          <List workers={probe.data.workers} />
        </>
      )}
    </>
  )
}

/* ---------- Enrolling ---------- */

function Enroll({ onEnrolled }: { onEnrolled: (e: Enrolled) => void }) {
  const tw = t.server.workers
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const n = name.trim()
    if (!n || busy) return
    setBusy(true)
    setError('')
    workersApi
      .enroll(n)
      .then((r) => {
        setName('')
        onEnrolled(r)
      })
      .catch((err: unknown) => setError(err instanceof ApiError && err.code === 'name_taken' ? tw.nameTaken : errorText(err, 'general')))
      .finally(() => setBusy(false))
  }
  return (
    <section className={styles.section} aria-labelledby="worker-enroll">
      <header className={styles.sectionHead}>
        <h2 id="worker-enroll">{tw.enrollTitle}</h2>
        <p>{tw.enrollHint}</p>
      </header>
      <form className={styles.enroll} onSubmit={submit}>
        <TextInput
          aria-labelledby="worker-enroll"
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? 'worker-enroll-error' : undefined}
          placeholder={tw.namePlaceholder}
          value={name}
          maxLength={64}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => {
            setName(e.target.value)
            setError('')
          }}
        />
        <Button type="submit" variant="secondary" icon={<Plus size={16} aria-hidden="true" />} disabled={!name.trim()} busy={busy}>
          {tw.enroll}
        </Button>
      </form>
      {error && (
        <p id="worker-enroll-error" className={styles.error} role="alert">
          {error}
        </p>
      )}
    </section>
  )
}

/** The token, this once: copied, then « noted » closes it for good. */
function TokenOnce({ enrolled, onDone }: { enrolled: Enrolled; onDone: () => void }) {
  const tw = t.server.workers
  const [copied, setCopied] = useState(false)
  const [kept, setKept] = useState(false)
  const box = useRef<HTMLElement>(null)
  // Brought into view and announced: the one moment the token exists on screen.
  useEffect(() => box.current?.focus(), [])
  const copy = () =>
    void copyText(enrolled.token).then((ok) => {
      if (!ok) return toast(tw.copyFailed)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    })
  return (
    <section ref={box} tabIndex={-1} className={styles.token} aria-labelledby="worker-token-title">
      <h2 id="worker-token-title" className={styles.tokenTitle}>
        <KeyRound size={18} aria-hidden="true" />
        {tw.tokenTitle(enrolled.worker.name)}
      </h2>
      <p className={styles.notice} data-tone="warning">
        <TriangleAlert size={16} aria-hidden="true" />
        <span>{tw.tokenOnce}</span>
      </p>
      <div className={styles.tokenRow}>
        <code className={styles.tokenValue} aria-label={tw.tokenLabel}>
          {enrolled.token}
        </code>
        <Button variant="secondary" size="sm" icon={copied ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />} onClick={copy}>
          {copied ? tw.copied : tw.copy}
        </Button>
      </div>
      <p className={styles.tokenHow}>{tw.tokenHow}</p>
      {!enrolled.internal_api && <p className={styles.tokenHow}>{tw.tokenNoApi}</p>}
      <label className={styles.kept}>
        <input type="checkbox" checked={kept} onChange={(e) => setKept(e.target.checked)} />
        {tw.kept}
      </label>
      <div>
        <Button variant="primary" size="sm" disabled={!kept} onClick={onDone}>
          {t.common.done}
        </Button>
      </div>
    </section>
  )
}

/* ---------- The enrolled workers ---------- */

function List({ workers }: { workers: Worker[] }) {
  const tw = t.server.workers
  return (
    <section className={styles.section} aria-labelledby="worker-list">
      <header className={styles.sectionHead}>
        <h2 id="worker-list">{tw.listTitle}</h2>
        <p>{workers.length ? tw.count(workers.length) : tw.none}</p>
      </header>
      {workers.length > 0 && (
        <ul className={styles.list}>
          {workers.map((w) => (
            <Row key={w.id} w={w} />
          ))}
        </ul>
      )}
    </section>
  )
}

function Row({ w }: { w: Worker }) {
  const tw = t.server.workers
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  // The row's revoke button gets the focus back when the question closes.
  const row = useRef<HTMLLIElement>(null)
  const revoke = () => {
    setAsking(false)
    setBusy(true)
    workersApi
      .revoke(w.id)
      .then(() => toast(tw.revoked(w.name)))
      .catch((err: unknown) => {
        toast(errorText(err, 'general'))
        setBusy(false)
      })
  }
  const types = w.types.map((ty) => tw.types[ty] ?? ty).join(', ')
  return (
    <li ref={row} className={styles.row}>
      <span className={styles.icon} aria-hidden="true">
        <Server size={18} strokeWidth={1.7} />
      </span>
      <span className={styles.text}>
        <span className={styles.name}>{w.name}</span>
        <span className={styles.detail}>
          {w.last_seen_at ? tw.seen(formatRelative(w.last_seen_at)) : tw.neverSeen}
          {w.version && ` · ${tw.version(w.version)}`}
        </span>
        <span className={styles.detail}>
          {tw.enrolledOn(formatDate(w.created_at))}
          {types && ` · ${tw.does(types)}`}
        </span>
      </span>
      {asking ? (
        <span className={styles.confirm} role="group" aria-label={tw.revokeAsk(w.name)}>
          <span className={styles.confirmText}>{tw.revokeAsk(w.name)}</span>
          <ConfirmActions confirm={tw.revokeConfirm} onConfirm={revoke} onCancel={() => setAsking(false)} back={() => row.current?.querySelector<HTMLButtonElement>('button[data-revoke]')} className={styles.confirmButtons} />
        </span>
      ) : (
        <Button data-revoke="" variant="ghost" size="sm" icon={<Unplug size={15} aria-hidden="true" />} busy={busy} onClick={() => setAsking(true)} aria-label={tw.revokeLabel(w.name)}>
          {tw.revoke}
        </Button>
      )}
    </li>
  )
}
