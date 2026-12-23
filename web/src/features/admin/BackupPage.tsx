import { Check, CircleAlert, Cloud, Copy, Download, HardDrive, KeyRound, Pencil, Plus, ShieldCheck, Trash2, TriangleAlert } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { optional } from '../../api/resources/admin'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Field, Select, TextInput } from '../../design/primitives/Field'
import { Segmented } from '../../design/primitives/Segmented'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { formatBytes, formatDate, formatRelative, t } from '../../i18n'
import styles from './BackupPage.module.css'
import { backupApi, backupError, backupResource, headline, reasonText } from './backup'
import type { BackupDestination, BackupSchedule, BackupState } from './backup'
import { copyText } from './errorReports'
import { FolderPicker } from './FolderPicker'
import { lastGroupMatches, newRecoveryKey } from './recoveryKey'
import { ConfirmActions, PageHeader, Pill } from './ui'

/*
 * Gestion › Serveur › Sauvegarde hors site (ADR 0070): the recovery key, the
 * places that receive the encrypted copies, when, and how the last ones went.
 * Says plainly what is not in them (the media) and what losing the key costs.
 */

export function BackupPage() {
  const tb = t.server.backup
  const probe = optional(useResource(backupResource))

  return (
    <>
      <PageHeader title={tb.title} description={tb.description} />
      {probe.state === 'loading' && <p className={styles.wait}>{tb.reading}</p>}
      {probe.state === 'missing' && <p className={styles.wait}>{tb.missing}</p>}
      {probe.state === 'failed' && <p className={styles.wait}>{tb.failed}</p>}
      {probe.state === 'ok' && (
        <>
          <Band s={probe.data} />
          <section className={styles.section} aria-labelledby="backup-content">
            <h2 id="backup-content">{tb.contentTitle}</h2>
            <ul className={styles.content}>
              <li>
                <ShieldCheck size={17} aria-hidden="true" />
                <span>{tb.contentIn}</span>
              </li>
              <li data-out="">
                <TriangleAlert size={17} aria-hidden="true" />
                <span>{tb.contentOut}</span>
              </li>
            </ul>
          </section>
          <KeySection s={probe.data} />
          <Places s={probe.data} />
          {probe.data.key && <ScheduleSection s={probe.data.schedule} />}
          <section className={styles.section} aria-labelledby="backup-restore">
            <h2 id="backup-restore">{tb.restoreTitle}</h2>
            <p className={styles.lead}>{tb.restoreText}</p>
            {/* i18n-ignore: a command */}
            <code className={styles.command}>protoflix backup restore protoflix-….pfbackup</code>
          </section>
        </>
      )}
    </>
  )
}

function Band({ s }: { s: BackupState }) {
  const tb = t.server.backup
  const [busy, setBusy] = useState(false)
  const h = headline(s)
  const tone = h.kind === 'good' ? 'ok' : h.kind === 'running' || h.kind === 'waiting' ? 'info' : 'warning'
  const text = h.kind === 'good' ? tb.head.good(formatRelative(h.at)) : h.kind === 'failing' ? tb.head.failing(h.count) : tb.head[h.kind]
  const run = () => {
    setBusy(true)
    backupApi
      .run()
      .then(() => toast(tb.runAsked))
      .catch((err: unknown) => toast(backupError(err)))
      .finally(() => setBusy(false))
  }
  return (
    <div className={styles.band} data-tone={tone}>
      {tone === 'ok' ? <Check size={20} aria-hidden="true" /> : <CircleAlert size={20} aria-hidden="true" />}
      <p role="status">
        <strong>{text}</strong>
        {s.next_at && h.kind !== 'running' && <span>{tb.next(formatDate(s.next_at, { weekday: 'long', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' }))}</span>}
      </p>
      {s.key && s.destinations.length > 0 && (
        <Button variant="secondary" size="sm" busy={busy || s.running} onClick={run}>
          {tb.run}
        </Button>
      )}
    </div>
  )
}

/* ---------- The recovery key ---------- */

function KeySection({ s }: { s: BackupState }) {
  const tb = t.server.backup
  const [open, setOpen] = useState<'new' | 'check' | null>(null)
  return (
    <section className={styles.section} aria-labelledby="backup-key">
      <h2 id="backup-key">{tb.keyTitle}</h2>
      <p className={styles.lead}>{tb.keyHint}</p>
      <p className={styles.notice}>
        <TriangleAlert size={16} aria-hidden="true" />
        <span>{tb.keyLost}</span>
      </p>
      {s.key && <p className={styles.keyLine}>{tb.keySince(s.key.id, formatDate(s.key.created_at))}</p>}
      {open === 'new' ? (
        <NewKey replaces={!!s.key} onClose={() => setOpen(null)} />
      ) : open === 'check' ? (
        <CheckKey onClose={() => setOpen(null)} />
      ) : (
        <div className={styles.actions}>
          {s.key && (
            <Button variant="secondary" size="sm" icon={<Check size={15} aria-hidden="true" />} onClick={() => setOpen('check')}>
              {tb.keyCheck}
            </Button>
          )}
          <Button variant={s.key ? 'ghost' : 'primary'} size="sm" icon={<KeyRound size={15} aria-hidden="true" />} onClick={() => setOpen('new')}>
            {s.key ? tb.keyReplace : tb.keyCreate}
          </Button>
        </div>
      )}
    </section>
  )
}

/** Drawn in this browser, kept by the person, then sent once: the server keeps its public half. */
function NewKey({ replaces, onClose }: { replaces: boolean; onClose: () => void }) {
  const tb = t.server.backup
  const [key] = useState(newRecoveryKey)
  const [copied, setCopied] = useState(false)
  const [last, setLast] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState('')
  const [error, setError] = useState('')
  const box = useRef<HTMLFormElement>(null)
  useEffect(() => box.current?.focus(), [])

  const copy = () =>
    void copyText(key).then((ok) => {
      if (!ok) return toast(tb.keyCopyFailed)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    })
  const save = () => {
    const text = tb.keyFileText(key, location.host, formatDate(new Date().toISOString()))
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = tb.keyFile
    a.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    if (!lastGroupMatches(key, last)) return setWrong(tb.keyLastWrong)
    setBusy(true)
    setError('')
    backupApi
      .setKey(key, password)
      .then(() => {
        toast(tb.keyReady)
        onClose()
      })
      .catch((err: unknown) => {
        setError(backupError(err))
        setBusy(false)
      })
  }
  return (
    <form ref={box} tabIndex={-1} className={styles.panel} aria-labelledby="backup-new-key" onSubmit={submit}>
      <h3 id="backup-new-key">{tb.keyNew}</h3>
      <p className={styles.lead}>{tb.keyKeep}</p>
      {replaces && <p className={styles.lead}>{tb.keyReplaceHint}</p>}
      <code className={styles.keyValue} aria-label={tb.keyLabel}>
        {key}
      </code>
      <div className={styles.actions}>
        <Button type="button" variant="secondary" size="sm" icon={copied ? <Check size={15} aria-hidden="true" /> : <Copy size={15} aria-hidden="true" />} onClick={copy}>
          {copied ? tb.keyCopied : tb.keyCopy}
        </Button>
        <Button type="button" variant="secondary" size="sm" icon={<Download size={15} aria-hidden="true" />} onClick={save}>
          {tb.keySave}
        </Button>
      </div>
      <Field label={tb.keyLast} hint={tb.keyLastHint} error={wrong}>
        <TextInput
          value={last}
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          maxLength={8}
          onChange={(e) => {
            setLast(e.target.value)
            setWrong('')
          }}
        />
      </Field>
      <Password value={password} onChange={setPassword} />
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
      <div className={styles.actions}>
        <Button type="submit" size="sm" busy={busy} disabled={!last.trim() || !password}>
          {tb.keyUse}
        </Button>
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          {t.common.cancel}
        </Button>
      </div>
    </form>
  )
}

function CheckKey({ onClose }: { onClose: () => void }) {
  const tb = t.server.backup
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [answer, setAnswer] = useState<{ id: string; matches: boolean } | null>(null)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy || !typed.trim()) return
    setBusy(true)
    backupApi
      .checkKey(typed)
      .then(setAnswer)
      .catch((err: unknown) => setError(backupError(err)))
      .finally(() => setBusy(false))
  }
  return (
    <form className={styles.panel} onSubmit={submit}>
      <Field label={tb.keyLabel} hint={tb.keyCheckHint} error={error}>
        <TextInput
          value={typed}
          autoFocus
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => {
            setTyped(e.target.value)
            setError('')
            setAnswer(null)
          }}
        />
      </Field>
      {answer && (
        <p className={styles.answer} data-ok={answer.matches || undefined} role="status">
          {answer.matches ? tb.keyMatches : tb.keyDiffers(answer.id)}
        </p>
      )}
      <div className={styles.actions}>
        <Button type="submit" size="sm" busy={busy} disabled={!typed.trim()}>
          {tb.keyCheckRun}
        </Button>
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          {t.common.close}
        </Button>
      </div>
    </form>
  )
}

function Password({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const tb = t.server.backup
  return (
    <Field label={tb.password} hint={tb.passwordHint}>
      <TextInput type="password" autoComplete="current-password" value={value} onChange={(e) => onChange(e.target.value)} />
    </Field>
  )
}

/* ---------- The destinations ---------- */

function Places({ s }: { s: BackupState }) {
  const tb = t.server.backup
  const [form, setForm] = useState<BackupDestination | 'new' | null>(null)
  return (
    <section className={styles.section} aria-labelledby="backup-places">
      <h2 id="backup-places">{tb.placesTitle}</h2>
      <p className={styles.lead}>{s.destinations.length ? tb.placesHint : `${tb.placesNone} ${tb.placesHint}`}</p>
      {s.destinations.length > 0 && (
        <ul className={styles.list}>
          {s.destinations.map((d) => (
            <Place key={d.id} d={d} onEdit={() => setForm(d)} />
          ))}
        </ul>
      )}
      {form ? (
        <PlaceForm key={form === 'new' ? 'new' : form.id} of={form === 'new' ? null : form} onClose={() => setForm(null)} />
      ) : (
        <div className={styles.actions}>
          <Button variant="secondary" size="sm" icon={<Plus size={15} aria-hidden="true" />} disabled={!s.key} onClick={() => setForm('new')}>
            {tb.add}
          </Button>
          {!s.key && <span className={styles.muted}>{tb.addNeedsKey}</span>}
        </div>
      )}
    </section>
  )
}

function Place({ d, onEdit }: { d: BackupDestination; onEdit: () => void }) {
  const tb = t.server.backup
  const [asking, setAsking] = useState(false)
  const row = useRef<HTMLLIElement>(null)
  const remove = () => {
    setAsking(false)
    backupApi
      .remove(d.id)
      .then(() => toast(tb.removed))
      .catch((err: unknown) => toast(backupError(err)))
  }
  const Icon = d.kind === 's3' ? Cloud : HardDrive
  return (
    <li ref={row} className={styles.row}>
      <span className={styles.icon} aria-hidden="true">
        <Icon size={18} strokeWidth={1.7} />
      </span>
      <div className={styles.text}>
        <span className={styles.name}>{d.label}</span>
        <span className={styles.detail}>{d.last_success_at ? tb.lastSuccess(formatRelative(d.last_success_at), formatBytes(d.last_size_bytes)) : tb.never}</span>
        {d.last_success_at && <span className={styles.detail}>{tb.copies(d.copies, d.keep)}</span>}
        {d.failures > 0 && d.last_error && (
          <span className={styles.problem}>
            {tb.failures(d.failures)} · {reasonText(d.last_error)}
          </span>
        )}
        {d.failures === 0 && d.skipped_files > 0 && <span className={styles.problem}>{tb.skipped(d.skipped_files)}</span>}
      </div>
      <Pill tone={d.failures > 0 ? 'danger' : d.last_success_at ? 'success' : 'neutral'} dot>
        {d.failures > 0 ? tb.failing : d.last_success_at ? tb.ok : tb.waiting}
      </Pill>
      {asking ? (
        <div className={styles.confirm} role="group" aria-label={tb.removeAsk}>
          <span>{tb.removeAsk}</span>
          <ConfirmActions confirm={tb.remove} onConfirm={remove} onCancel={() => setAsking(false)} back={() => row.current?.querySelector<HTMLButtonElement>('button[data-remove]')} className={styles.actions} />
        </div>
      ) : (
        <span className={styles.rowActions}>
          <Button variant="ghost" size="sm" icon={<Pencil size={15} aria-hidden="true" />} onClick={onEdit} aria-label={tb.editLabel(d.label)}>
            {tb.edit}
          </Button>
          <Button data-remove="" variant="ghost" size="sm" icon={<Trash2 size={15} aria-hidden="true" />} onClick={() => setAsking(true)} aria-label={tb.removeLabel(d.label)}>
            {tb.remove}
          </Button>
        </span>
      )}
    </li>
  )
}

function PlaceForm({ of, onClose }: { of: BackupDestination | null; onClose: () => void }) {
  const tb = t.server.backup
  const [kind, setKind] = useState<'folder' | 's3'>(of?.kind ?? 'folder')
  const [path, setPath] = useState(of?.path ?? '')
  const [s3, setS3] = useState({ endpoint: '', region: '', bucket: '', prefix: '', access_key_id: '', ...of?.s3 })
  const [secret, setSecret] = useState('')
  const [keep, setKeep] = useState(String(of?.keep ?? 7))
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const set = (k: keyof typeof s3) => (e: { target: { value: string } }) => setS3({ ...s3, [k]: e.target.value })
  const text = { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } as const
  const complete = kind === 'folder' ? path : s3.endpoint && s3.bucket && s3.access_key_id && (secret || of)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    if (kind === 'folder' && !path) return setError(tb.chooseFolder)
    setBusy(true)
    setError('')
    backupApi
      .save(of?.id ?? null, { kind, keep: Number(keep), password, ...(kind === 'folder' ? { path } : { s3, secret_access_key: secret || undefined }) })
      .then(() => {
        toast(tb.saved)
        onClose()
      })
      .catch((err: unknown) => {
        setError(backupError(err))
        setBusy(false)
      })
  }
  // The folder explorer has a form of its own (a typed path): it stays outside this one.
  return (
    <div className={styles.panel} role="group" aria-labelledby="backup-place-form">
      <h3 id="backup-place-form">{of ? tb.editTitle : tb.add}</h3>
      {!of && (
        <Segmented
          label={tb.kind}
          value={kind}
          onChange={(k) => {
            setKind(k)
            setError('')
          }}
          options={[
            { id: 'folder', label: tb.kinds.folder },
            { id: 's3', label: tb.kinds.s3 },
          ]}
        />
      )}
      <p className={styles.lead}>{kind === 'folder' ? tb.folderHint : tb.s3Hint}</p>
      {kind === 'folder' && <FolderPicker path={path} onPath={setPath} test={null} testing={false} />}
      <form className={styles.form} onSubmit={submit}>
        {kind === 's3' && (
          <>
            <Field label={tb.endpoint} hint={tb.endpointHint}>
              {/* i18n-ignore: an address */}
              <TextInput {...text} inputMode="url" placeholder="https://s3.fr-par.scw.cloud" value={s3.endpoint} onChange={set('endpoint')} />
            </Field>
            <Field label={tb.region} hint={tb.regionHint}>
              <TextInput {...text} value={s3.region} onChange={set('region')} />
            </Field>
            <Field label={tb.bucket}>
              <TextInput {...text} value={s3.bucket} onChange={set('bucket')} />
            </Field>
            <Field label={tb.prefix} hint={tb.optional}>
              <TextInput {...text} value={s3.prefix} onChange={set('prefix')} />
            </Field>
            <Field label={tb.accessKey}>
              <TextInput {...text} value={s3.access_key_id} onChange={set('access_key_id')} />
            </Field>
            <Field label={tb.secretKey} hint={of ? tb.secretKept : undefined}>
              <TextInput type="password" autoComplete="new-password" value={secret} onChange={(e) => setSecret(e.target.value)} />
            </Field>
          </>
        )}
        <Field label={tb.keep} hint={tb.keepHint}>
          <TextInput type="number" inputMode="numeric" min={1} max={365} required value={keep} onChange={(e) => setKeep(e.target.value)} />
        </Field>
        <Password value={password} onChange={setPassword} />
        {error && (
          <p className={styles.error} role="alert">
            {error}
          </p>
        )}
        <div className={styles.actions}>
          <Button type="submit" size="sm" busy={busy} disabled={!complete || !password || !keep}>
            {tb.save}
          </Button>
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>
            {t.common.cancel}
          </Button>
        </div>
      </form>
    </div>
  )
}

/* ---------- When ---------- */

function ScheduleSection({ s }: { s: BackupSchedule }) {
  const tb = t.server.backup
  const change = (next: Partial<BackupSchedule>) => backupApi.schedule({ ...s, ...next }).catch((err: unknown) => toast(backupError(err)))
  return (
    <section className={styles.section} aria-labelledby="backup-schedule">
      <h2 id="backup-schedule">{tb.scheduleTitle}</h2>
      <div className={styles.schedule}>
        <label className={styles.switchLine}>
          <span>{tb.auto}</span>
          <Switch checked={s.enabled} onChange={(enabled) => void change({ enabled })} />
        </label>
        {s.enabled && (
          <>
            <Segmented
              label={tb.every}
              value={s.every_days === 7 ? 'week' : 'day'}
              onChange={(v) => void change({ every_days: v === 'week' ? 7 : 1 })}
              options={[
                { id: 'day', label: tb.daily },
                { id: 'week', label: tb.weekly },
              ]}
            />
            <Field label={tb.hour} hint={tb.hourHint}>
              <Select value={s.hour} onChange={(e) => void change({ hour: Number(e.target.value) })}>
                {Array.from({ length: 24 }, (_, h) => (
                  <option key={h} value={h}>
                    {`${String(h).padStart(2, '0')}:00`}
                  </option>
                ))}
              </Select>
            </Field>
          </>
        )}
      </div>
    </section>
  )
}
