import { ChevronDown, Copy, Download, FileText, Search, Send, Trash2 } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { optional } from '../../api/resources/admin'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { toast } from '../../design/primitives/toast'
import { formatDate, formatRelative, t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { pageTitle } from '../../lib/title'
import styles from './ErrorsPage.module.css'
import { copyText, diagnosticApi, diagnosticName, diagnosticText, errorReportsApi, loggingApi, loggingResource, pendingReportsResource, recentErrorsResource, reportText } from './errorReports'
import type { DiagnosticBundle as DiagnosticBundleData, ErrorGroup, ErrorReport, RecentErrors } from './errorReports'
import { ConfirmActions, PageHeader, Pill, Segmented } from './ui'

/* Gestion › Serveur › Erreurs récentes (ADR 0053, lot 0). */

export function ErrorsPage() {
  const te = t.server.errors
  // ?reference=… : the lines of the request a person saw fail (the reference their error showed).
  const [params, setParams] = useSearchParams()
  const reference = (params.get('reference') ?? '').trim().toLowerCase()
  const valid = /^[0-9a-z._-]{8,64}$/.test(reference)
  const probe = optional(useResource(recentErrorsResource, valid ? reference : ''))
  // Reached under Serveur (serveur/erreurs), like the guardian: the tab's title comes after the server page's.
  const title = t.shell.nav.adminPage(te.title)
  useEffect(() => {
    const later = setTimeout(() => (document.title = pageTitle(title)))
    return () => clearTimeout(later)
  }, [title])
  return (
    <>
      <PageHeader title={te.title} description={te.description} />
      <ReportSetting />
      <LevelSetting />
      <DiagnosticBundle />
      <ReferenceSearch
        value={params.get('reference') ?? ''}
        onChange={(v) => setParams(v ? { reference: v } : {}, { replace: true })}
        invalid={reference !== '' && !valid}
      />
      {probe.state === 'loading' && <p className={styles.wait}>{te.reading}</p>}
      {probe.state === 'missing' && <p className={styles.wait}>{te.missing}</p>}
      {probe.state === 'failed' && <p className={styles.wait}>{te.failed}</p>}
      {probe.state === 'ok' && <Groups data={probe.data} filtered={valid} />}
    </>
  )
}

/* ---------- Finding a reference ---------- */

function ReferenceSearch({ value, onChange, invalid }: { value: string; onChange: (v: string) => void; invalid: boolean }) {
  const te = t.server.errors
  const id = useId()
  return (
    <div className={styles.search}>
      <label htmlFor={id} className={styles.searchLabel}>
        {te.findReference}
      </label>
      <span className={styles.searchField}>
        <Search size={16} aria-hidden="true" />
        <input
          id={id}
          type="search"
          inputMode="text"
          autoComplete="off"
          spellCheck={false}
          placeholder={te.referencePlaceholder}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          aria-invalid={invalid || undefined}
          aria-describedby={`${id}-hint`}
        />
      </span>
      <p id={`${id}-hint`} className={styles.searchHint}>
        {invalid ? te.referenceTooShort : te.referenceHint}
      </p>
    </div>
  )
}

/* ---------- The journal's level ---------- */

/** Detailed lines (debug) for an hour, to understand a problem; the journal comes back to normal by itself. */
function LevelSetting() {
  const te = t.server.errors
  const probe = optional(useResource(loggingResource))
  const [busy, setBusy] = useState(false)
  if (probe.state !== 'ok') return null
  const st = probe.data
  const detailed = st.level === 'debug'
  const set = (on: boolean) => {
    if (busy || on === detailed) return
    setBusy(true)
    loggingApi
      .set(on ? 'debug' : st.base)
      .then(() => toast(on ? te.levelOn : te.levelOff))
      .catch((e: unknown) => toast(e instanceof ApiError ? e.message : te.failed))
      .finally(() => setBusy(false))
  }
  return (
    <section className={styles.setting} aria-labelledby="log-level-setting">
      <div className={styles.settingText}>
        <h2 id="log-level-setting" className={styles.settingTitle}>
          {te.levelTitle}
        </h2>
        <p>{te.levelText}</p>
        {st.until && <p className={styles.muted}>{te.levelUntil(formatDate(st.until, { hour: '2-digit', minute: '2-digit' }))}</p>}
      </div>
      <Segmented
        label={te.levelTitle}
        value={detailed ? 'debug' : 'normal'}
        onChange={(v) => set(v === 'debug')}
        options={[
          { id: 'normal', label: te.levelNormal },
          { id: 'debug', label: te.levelDebug },
        ]}
      />
    </section>
  )
}

/* ---------- The diagnostic bundle ---------- */

/** Copied or downloaded in one click, to describe a problem; made again at each click. */
function DiagnosticBundle() {
  const te = t.server.errors
  const [busy, setBusy] = useState(false)
  const run = (then: (b: DiagnosticBundleData) => Promise<void> | void) => {
    if (busy) return
    setBusy(true)
    diagnosticApi
      .get()
      .then(then)
      .catch((e: unknown) => toast(e instanceof ApiError ? e.message : te.diagnosticFailed))
      .finally(() => setBusy(false))
  }
  const copy = () =>
    run(async (b) => {
      toast((await copyText(diagnosticText(b))) ? te.diagnosticCopied : te.diagnosticCopyFailed)
    })
  const download = () =>
    run((b) => {
      const url = URL.createObjectURL(new Blob([diagnosticText(b)], { type: 'application/json' }))
      const a = document.createElement('a')
      a.href = url
      a.download = diagnosticName(b)
      document.body.append(a)
      a.click()
      a.remove()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    })
  return (
    <section className={styles.setting} aria-labelledby="diagnostic-bundle">
      <div className={styles.settingText}>
        <h2 id="diagnostic-bundle" className={styles.settingTitle}>
          {te.diagnosticTitle}
        </h2>
        <p>{te.diagnosticText}</p>
      </div>
      <div className={styles.diagnosticActions}>
        <Button variant="secondary" size="sm" icon={<Copy size={15} aria-hidden="true" />} onClick={copy} disabled={busy}>
          {te.diagnosticCopy}
        </Button>
        <Button variant="secondary" size="sm" icon={<Download size={15} aria-hidden="true" />} onClick={download} disabled={busy}>
          {te.diagnosticDownload}
        </Button>
      </div>
    </section>
  )
}

/* ---------- The admin's choice ---------- */

function ReportSetting() {
  const te = t.server.errors
  const pending = optional(useResource(pendingReportsResource))
  const [busy, setBusy] = useState(false)
  const [askAuto, setAskAuto] = useState(false)
  const [askSending, setAskSending] = useState(false)
  if (pending.state !== 'ok') return null
  const { mode, reception, sending_enabled: sendingOn } = pending.data
  const run = (p: Promise<unknown>, done: string) => {
    setBusy(true)
    p.then(() => toast(done))
      .catch((e: unknown) => toast(e instanceof ApiError ? e.message : te.failed))
      .finally(() => setBusy(false))
  }
  const choose = (m: 'ask' | 'never' | 'auto') => {
    if (m === mode || busy) return
    // Automatic sending is chosen knowing what leaves (ADR 0053 § 2).
    if (m === 'auto' && !askAuto) return setAskAuto(true)
    setAskAuto(false)
    run(errorReportsApi.setMode(m), te.modeSaved[m])
  }
  const switchSending = (on: boolean) => {
    if (on === sendingOn || busy) return
    // Switched on knowing what leaves and where; off at once.
    if (on && !askSending) return setAskSending(true)
    setAskSending(false)
    run(errorReportsApi.setSending(on), on ? te.sendingSaved.on : te.sendingSaved.off)
  }
  return (
    <section className={styles.setting} aria-labelledby="error-reports-setting">
      <div className={styles.settingText}>
        <h2 id="error-reports-setting" className={styles.settingTitle}>
          {te.settingTitle}
        </h2>
        <p>{reception ? te.sendingText(reception) : te.sendingUnavailable}</p>
        {askSending && (
          <div className={styles.autoConfirm}>
            <p>{te.sendingConfirm(reception)}</p>
            <ConfirmActions confirm={te.sendingConfirmYes} onConfirm={() => switchSending(true)} onCancel={() => setAskSending(false)} />
          </div>
        )}
        {askAuto && (
          <div className={styles.autoConfirm}>
            <p>{te.autoConfirm}</p>
            <ConfirmActions confirm={te.autoConfirmYes} onConfirm={() => choose('auto')} onCancel={() => setAskAuto(false)} />
          </div>
        )}
        {reception && !sendingOn && <p className={styles.muted}>{te.autoLater}</p>}
      </div>
      <div className={styles.settingControls}>
        {reception && (
          <Segmented
            label={te.sendingLabel}
            value={sendingOn ? 'on' : 'off'}
            onChange={(v) => switchSending(v === 'on')}
            options={[
              { id: 'off', label: te.sendingOff },
              { id: 'on', label: te.sendingOn },
            ]}
          />
        )}
        <Segmented
          label={te.modeLabel}
          value={mode}
          onChange={choose}
          options={[
            { id: 'ask', label: te.modes.ask },
            ...(sendingOn ? [{ id: 'auto' as const, label: te.modes.auto }] : []),
            { id: 'never', label: te.modes.never },
          ]}
        />
      </div>
    </section>
  )
}

/* ---------- The groups ---------- */

function Groups({ data, filtered }: { data: RecentErrors; filtered: boolean }) {
  const te = t.server.errors
  const [level, setLevel] = useState<'all' | 'error'>('all')
  const [asking, setAsking] = useState(false)
  const [report, setReport] = useState<string | null>(null)
  const groups = level === 'error' ? data.groups.filter((g) => g.level === 'ERROR') : data.groups
  const clear = () =>
    errorReportsApi
      .clear()
      .then(() => toast(te.cleared))
      .catch((e: unknown) => toast(e instanceof ApiError ? e.message : te.failed))
      .finally(() => setAsking(false))

  return (
    <section className={styles.list} aria-label={te.title}>
      <div className={styles.toolbar}>
        <Segmented
          label={te.filter}
          value={level}
          onChange={setLevel}
          options={[
            { id: 'all', label: te.levels.all, count: data.groups.length },
            { id: 'error', label: te.levels.error, count: data.groups.filter((g) => g.level === 'ERROR').length },
          ]}
        />
        <span className={styles.since}>
          {te.since(formatDate(data.since, { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' }))}
          {data.dropped > 0 && ` · ${te.dropped(data.dropped)}`}
        </span>
        {data.groups.length > 0 &&
          (asking ? (
            <ConfirmActions confirm={te.clearConfirm} onConfirm={clear} onCancel={() => setAsking(false)} />
          ) : (
            <Button size="sm" variant="subtle" icon={<Trash2 size={15} aria-hidden="true" />} onClick={() => setAsking(true)}>
              {te.clear}
            </Button>
          ))}
      </div>
      {groups.length === 0 ? (
        <p className={styles.wait}>{filtered ? te.referenceNone : level === 'error' ? te.noneErrors : te.none}</p>
      ) : (
        <ul className={styles.groups}>
          {groups.map((g) => (
            <Group key={g.id} g={g} onReport={setReport} open={filtered} />
          ))}
        </ul>
      )}
      {report && <ReportDialog group={report} onClose={() => setReport(null)} />}
    </section>
  )
}

function Group({ g, onReport, open: opened }: { g: ErrorGroup; onReport: (id: string) => void; open: boolean }) {
  const te = t.server.errors
  // Found by its reference: its lines are what was looked for.
  const [open, setOpen] = useState(opened)
  const body = useId()
  const level = g.level === 'ERROR' ? 'ERROR' : 'WARN'
  return (
    <li className={styles.group} data-level={level}>
      <div className={styles.head}>
        <Pill tone={level === 'ERROR' ? 'danger' : 'warning'} dot>
          {te.level[level]}
        </Pill>
        <div className={styles.what}>
          <p className={styles.message}>{g.message}</p>
          <p className={styles.meta}>
            {g.component && <span>{g.component}</span>}
            <span>{te.count(g.count)}</span>
            <span>{te.lastSeen(formatRelative(g.last_seen))}</span>
          </p>
        </div>
        <Button size="sm" variant="secondary" icon={<FileText size={15} aria-hidden="true" />} onClick={() => onReport(g.id)}>
          {te.viewReport}
        </Button>
        <button type="button" className={styles.toggle} aria-expanded={open} aria-controls={open ? body : undefined} onClick={() => setOpen(!open)} aria-label={te.latest}>
          <ChevronDown size={18} aria-hidden="true" />
        </button>
      </div>
      {open && (
        <div id={body} className={styles.body}>
          {g.source && (
            <p className={styles.source}>
              <span className={styles.muted}>{te.where}</span> <code>{g.source}</code>
            </p>
          )}
          <h3 className={styles.latest}>{te.latest}</h3>
          <ol className={styles.samples}>
            {g.samples.map((s, i) => (
              <li key={i}>
                <p className={styles.sampleHead}>
                  <time dateTime={s.time}>{formatDate(s.time, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' })}</time>
                  {s.correlation_id && (
                    <span>
                      {te.reference} <code>{s.correlation_id}</code>
                    </span>
                  )}
                </p>
                {s.error && <pre className={styles.error}>{s.error}</pre>}
                {s.attrs && Object.keys(s.attrs).length > 0 && (
                  <dl className={styles.attrs}>
                    {Object.entries(s.attrs).map(([k, v]) => (
                      <div key={k}>
                        <dt>{k}</dt>
                        <dd>{v.includes('\n') ? <pre>{v}</pre> : v}</dd>
                      </div>
                    ))}
                  </dl>
                )}
              </li>
            ))}
          </ol>
        </div>
      )}
    </li>
  )
}

/* ---------- One report, shown exactly as it would leave ---------- */

function ReportDialog({ group, onClose }: { group: string; onClose: () => void }) {
  const te = t.server.errors
  const canSend = useResource(pendingReportsResource).data?.sending === 'send'
  const [busy, setBusy] = useState(false)
  const [report, setReport] = useState<ErrorReport | null | 'gone'>(null)
  useEffect(() => {
    let live = true
    errorReportsApi.report(group).then(
      (r) => live && setReport(r),
      () => live && setReport('gone'),
    )
    return () => {
      live = false
    }
  }, [group])
  const text = report && report !== 'gone' ? reportText([report]) : ''
  const copy = () =>
    copyText(text).then((ok) => {
      if (!ok) return toast(te.copyRefused)
      toast(te.copied(1))
      if (report && report !== 'gone') errorReportsApi.answer([report.fingerprint], 'copied').catch(() => {})
    })
  return (
    <Dialog labelledBy="error-report-title" onClose={onClose} size="wide">
      <div className={styles.dialog}>
        <h2 id="error-report-title" className={styles.dialogTitle}>
          {te.reportTitle}
        </h2>
        <p className={styles.dialogText}>{report === 'gone' ? te.reportGone : te.reportText}</p>
        {text && (
          <pre className={styles.report} tabIndex={0}>
            {text}
          </pre>
        )}
        <div className={styles.actions}>
          <Button variant="ghost" onClick={onClose}>
            {t.common.close}
          </Button>
          <Button variant={canSend ? 'secondary' : 'contrast'} icon={<Copy size={16} aria-hidden="true" />} disabled={!text} onClick={copy} data-autofocus={!canSend || undefined}>
            {te.copy(1)}
          </Button>
          {canSend && (
            <Button
              variant="contrast"
              icon={<Send size={16} aria-hidden="true" />}
              disabled={!text}
              busy={busy}
              data-autofocus
              onClick={() => {
                setBusy(true)
                errorReportsApi
                  .send([group])
                  .then((r) => toast(te.sent(r.sent)), () => toast(te.sendFailed))
                  .finally(() => setBusy(false))
              }}
            >
              {te.send(1)}
            </Button>
          )}
        </div>
      </div>
    </Dialog>
  )
}
