import { ArrowRight, Check, ChevronDown, CircleAlert, CloudDownload, Hourglass, Package, Power, PowerOff, RefreshCcw, RotateCcw, Sparkles } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { formatBytes, formatClock, formatDate, formatRelative, t } from '../../i18n'
import { useAdminSessions } from '../../lib/adminSessions'
import { Capabilities, Field } from './ModuleParts'
import parts from './ModuleParts.module.css'
import styles from './UpdatePanel.module.css'
import { clickError, failedBefore, isMajor, LATE_MS, notesOf, phaseOf, updatesApi, useInstall, useUpdates, windowOf } from './updates'
import type { AppUpdate, Install, Phase, UpdateStatus } from './updates'

/*
 * Gestion › Serveur › Mises à jour (ADR 0027). One surface whose look follows
 * where the server stands: handled elsewhere, off, up to date, a release to
 * install, downloading, waiting for the viewers, installing. The click that
 * restarts the server opens a screen that follows it until it is back.
 */

export const UPDATES_ANCHOR = 'mises-a-jour' // i18n-ignore: anchor

const mark: Record<Phase, LucideIcon> = {
  unmanaged: Package,
  unavailable: CircleAlert,
  off: PowerOff,
  current: Check,
  available: Sparkles,
  downloading: CloudDownload,
  waiting: Hourglass,
  applying: RefreshCcw,
}

/** The section of the server page; nothing on a server older than the updates. */
export function UpdatePanel() {
  const u = useUpdates()
  const tu = t.server.updates
  const head = useId()
  const box = useRef<HTMLElement>(null)
  const ready = u.state === 'ok'

  // Reached from a link (the overview, the module): brought into view once drawn.
  useEffect(() => {
    if (ready && location.hash === `#${UPDATES_ANCHOR}`) box.current?.scrollIntoView({ block: 'start' })
  }, [ready])

  if (u.state === 'missing') return null
  return (
    <section className={styles.section} id={UPDATES_ANCHOR} ref={box} aria-labelledby={head}>
      <header className={styles.head}>
        <h2 id={head}>{tu.title}</h2>
        <p>{tu.hint}</p>
      </header>
      {u.state === 'loading' && <p className={styles.wait}>{tu.reading}</p>}
      {u.state === 'failed' && <p className={styles.wait}>{tu.failed}</p>}
      {u.state === 'ok' && <Panel s={u.data} />}
      {u.state === 'ok' && u.data.enabled && !!u.data.apps?.length && <Apps apps={u.data.apps} />}
    </section>
  )
}

function Panel({ s }: { s: UpdateStatus }) {
  const phase = phaseOf(s)
  const { install, dismiss } = useInstall(s)
  const Icon = mark[phase]
  const tu = t.server.updates
  const latest = s.latest

  const title =
    phase === 'unmanaged'
      ? tu.unmanagedTitle
      : phase === 'unavailable'
        ? tu.unavailableTitle
      : phase === 'off'
        ? tu.offTitle
        : phase === 'current'
          ? tu.currentTitle
          : phase === 'downloading'
            ? tu.downloadingTitle(latest?.version ?? '')
            : phase === 'waiting' || phase === 'applying'
              ? tu.waitingTitle(latest?.version ?? '')
              : tu.availableTitle(latest?.version ?? '')

  return (
    <>
      <article className={styles.panel} data-phase={phase} aria-live="polite">
        <span className={styles.glow} aria-hidden="true" />
        <span className={styles.mark} aria-hidden="true">
          <Icon size={24} strokeWidth={1.8} />
        </span>
        <div className={styles.body}>
          <h3 className={styles.title}>{title}</h3>
          <Lead s={s} phase={phase} />
          <Detail s={s} phase={phase} />
        </div>
        <Actions s={s} phase={phase} />
        <Footer s={s} phase={phase} />
      </article>
      {install && <InstallScreen i={install} onClose={dismiss} />}
    </>
  )
}

/** The line under the title: when it was checked, when it was released. */
function Lead({ s, phase }: { s: UpdateStatus; phase: Phase }) {
  const tu = t.server.updates
  if (phase === 'unmanaged') return <p className={styles.lead}>{tu.unmanagedText}</p>
  if (phase === 'unavailable') return <p className={styles.lead}>{s.feature?.state_detail ?? tu.unavailableText}</p>
  if (phase === 'off')
    return (
      <>
        <p className={styles.lead}>{tu.offText}</p>
        {/* What switching them on means, said before the click. */}
        {s.feature && (
          <div className={styles.contacts}>
            <Capabilities m={s.feature} />
          </div>
        )}
      </>
    )
  if (phase === 'current')
    return (
      <p className={styles.lead}>
        <span className="tabular">{s.current_version}</span>
        <span className={styles.dot} aria-hidden="true" />
        {s.last_check ? tu.checkedAt(formatRelative(s.last_check)) : tu.neverChecked}
      </p>
    )
  const l = s.latest
  if (!l) return null
  return (
    <p className={styles.lead}>
      <span className={styles.versions}>
        <span className="tabular">{s.current_version}</span>
        <ArrowRight size={14} aria-hidden="true" />
        <span className="visually-hidden">{t.server.updates.to}</span>
        <b className="tabular">{l.version}</b>
      </span>
      <span className={`${styles.dot} ${styles.afterVersions}`} aria-hidden="true" />
      {tu.released(formatDate(l.released_at))}
      {l.size_bytes > 0 && (
        <>
          <span className={styles.dot} aria-hidden="true" />
          <span className="tabular">{formatBytes(l.size_bytes)}</span>
        </>
      )}
    </p>
  )
}

/** What the phase holds beyond its title: progress, the viewers waited for, the notes. */
function Detail({ s, phase }: { s: UpdateStatus; phase: Phase }) {
  const tu = t.server.updates
  const sessions = useAdminSessions()
  const l = s.latest
  const w = windowOf(s.feature)

  if (phase === 'downloading' && l) {
    const pct = Math.max(0, Math.min(1, s.progress))
    return (
      <div className={styles.progress}>
        <div className={styles.bar} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(pct * 100)} aria-label={tu.downloadingTitle(l.version)}>
          <span style={{ width: `${pct * 100}%` }} />
        </div>
        <p className={styles.small}>
          <span className="tabular">{Math.round(pct * 100)} %</span>
          {l.size_bytes > 0 && (
            <>
              <span className={styles.dot} aria-hidden="true" />
              <span className="tabular">{tu.downloaded(formatBytes(pct * l.size_bytes), formatBytes(l.size_bytes))}</span>
            </>
          )}
        </p>
        <p className={styles.small}>{tu.downloadingText}</p>
      </div>
    )
  }

  if (phase === 'waiting') {
    const playing = sessions.status === 'ok' ? sessions.items : []
    return <p className={styles.text}>{tu.waitingText(playing.length)}</p>
  }

  if (phase !== 'available' || !l) return null
  const major = isMajor(s.current_version, l.version)
  const failed = failedBefore(s)
  const auto = s.policy === 'auto'
  return (
    <>
      {failed && s.last_result && (
        <Note tone="danger" icon={CircleAlert} detail={s.last_result.error}>
          {tu.failedBefore(l.version, formatRelative(s.last_result.finished_at))}
        </Note>
      )}
      {major && (
        <Note tone="warn" icon={CircleAlert}>
          {tu.major}
        </Note>
      )}
      <Notes text={l.notes} />
      <p className={styles.small}>
        {tu.installNote}
        {auto && ` ${major ? tu.autoMajor : failed ? tu.autoAfterFailure : tu.autoTonight(w.start, w.end)}`}
      </p>
    </>
  )
}

/** Release notes, folded past a few lines. */
export function Notes({ text }: { text?: string }) {
  const [all, setAll] = useState(false)
  const blocks = notesOf(text)
  const tu = t.server.updates
  if (!blocks.length) return null
  const long = blocks.reduce((n, b) => n + (b.kind === 'ul' ? b.items.length : 2), 0) > 6
  const id = 'update-notes' // i18n-ignore: element id
  return (
    <div className={styles.notes}>
      <h4>{tu.notes}</h4>
      <div id={id} className={styles.notesText} data-folded={long && !all ? '' : undefined}>
        {blocks.map((b, i) =>
          b.kind === 'p' ? (
            <p key={i}>{b.text}</p>
          ) : (
            <ul key={i}>
              {b.items.map((it, j) => (
                <li key={j}>{it}</li>
              ))}
            </ul>
          ),
        )}
      </div>
      {long && (
        <button className={styles.fold} aria-expanded={all} aria-controls={id} onClick={() => setAll(!all)}>
          {all ? tu.lessNotes : tu.moreNotes}
        </button>
      )}
    </div>
  )
}

function Note({ tone, icon: Icon, detail, children }: { tone: 'warn' | 'danger'; icon: LucideIcon; detail?: string; children: ReactNode }) {
  return (
    <div className={styles.note} data-tone={tone}>
      <Icon size={16} strokeWidth={2} aria-hidden="true" />
      <div>
        <p>{children}</p>
        {detail && <Technical text={detail} />}
      </div>
    </div>
  )
}

/** The server's own words (English, technical): available, never in the way. */
function Technical({ text }: { text: string }) {
  return (
    <details className={styles.technical}>
      <summary>{t.server.updates.detail}</summary>
      <code>{text}</code>
    </details>
  )
}

/** The buttons of the phase, and what a refused click says. */
function Actions({ s, phase }: { s: UpdateStatus; phase: Phase }) {
  const tu = t.server.updates
  const [busy, setBusy] = useState<'check' | 'apply' | 'enable' | null>(null)
  const [error, setError] = useState('')
  const [said, setSaid] = useState('')
  const [force, setForce] = useState(false)

  const run = (what: 'check' | 'apply' | 'enable', call: () => Promise<UpdateStatus>) => {
    setBusy(what)
    setError('')
    setSaid('')
    call()
      .then((r) => {
        if (what === 'check' && !r.latest) setSaid(tu.nothingNew)
      })
      .catch((e: unknown) => setError(clickError(e, tu.errors)))
      .finally(() => setBusy(null))
  }

  let buttons: ReactNode = null
  if (phase === 'off')
    buttons = (
      <Button variant="secondary" icon={<Power size={16} />} busy={busy === 'enable'} onClick={() => run('enable', () => updatesApi.configure({ enabled: true }))}>
        {tu.turnOn}
      </Button>
    )
  else if (phase === 'current')
    buttons = (
      <Button variant="secondary" icon={<RefreshCcw size={16} />} busy={busy === 'check'} onClick={() => run('check', updatesApi.check)}>
        {tu.check}
      </Button>
    )
  else if (phase === 'available' && s.manual_install) buttons = <p className={styles.said}>{tu.manualNote}</p>
  else if (phase === 'available')
    buttons = (
      <Button
        variant="primary"
        icon={failedBefore(s) ? <RotateCcw size={16} /> : <CloudDownload size={16} />}
        busy={busy === 'apply'}
        onClick={() => run('apply', () => updatesApi.apply())}
      >
        {failedBefore(s) ? tu.retry : tu.install}
      </Button>
    )
  else if (phase === 'waiting')
    buttons = (
      <Button variant="secondary" busy={busy === 'apply'} onClick={() => setForce(true)}>
        {tu.installNow}
      </Button>
    )

  return (
    <div className={styles.actions}>
      {buttons}
      {said && (
        <p className={styles.said} role="status">
          {said}
        </p>
      )}
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
      {force && (
        <ForceDialog
          onCancel={() => setForce(false)}
          onConfirm={() => {
            setForce(false)
            run('apply', () => updatesApi.apply(true))
          }}
        />
      )}
    </div>
  )
}

/** Cutting the viewers short: said, with who they are, before the click. */
function ForceDialog({ onCancel, onConfirm }: { onCancel: () => void; onConfirm: () => void }) {
  const tu = t.server.updates
  const sessions = useAdminSessions()
  const playing = sessions.status === 'ok' ? sessions.items : []
  const head = useId()
  return (
    <Dialog labelledBy={head} onClose={onCancel}>
      <div className={styles.confirm}>
        <h2 id={head}>{tu.forceTitle}</h2>
        <p>{tu.forceText}</p>
        {playing.length > 0 && (
          <>
            <p className={styles.who}>{tu.forceWho(playing.length)}</p>
            <ul className={styles.viewers}>
              {playing.map((p) => (
                <li key={p.id}>
                  <b>{p.user}</b>
                  <span>
                    {p.title}
                    {p.subtitle ? ` · ${p.subtitle}` : ''}
                  </span>
                  <small>{p.device}</small>
                </li>
              ))}
            </ul>
          </>
        )}
        <footer>
          <Button variant="ghost" onClick={onCancel} data-autofocus>
            {t.common.cancel}
          </Button>
          <Button variant="danger" onClick={onConfirm}>
            {tu.forceConfirm}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}

/** Policy and the last installation, under a line. */
function Footer({ s, phase }: { s: UpdateStatus; phase: Phase }) {
  const tu = t.server.updates
  const [open, setOpen] = useState(false)
  if (phase === 'unmanaged' || phase === 'unavailable' || phase === 'off') return null
  const w = windowOf(s.feature)
  const r = s.last_result
  // A failure on the release on offer is already said above it.
  const showResult = r && !(phase === 'available' && failedBefore(s))
  return (
    <footer className={styles.foot}>
      <p>
        {s.policy === 'auto' ? tu.policyAuto(w.start, w.end) : tu.policyNotify}{' '}
        {/* A server older than its settings here has none to show. */}
        {s.feature && (
        <button className={styles.inline} aria-expanded={open} aria-controls="update-settings" onClick={() => setOpen((o) => !o)}>
          {open ? t.server.features.hide : tu.settings}
          <ChevronDown size={14} aria-hidden="true" className={styles.chevron} data-open={open || undefined} />
        </button>
        )}
      </p>
      {open && s.feature && <Settings s={{ ...s, feature: s.feature }} />}
      {showResult && (
        <p data-tone={r.ok ? 'ok' : 'down'}>
          {r.ok ? tu.lastOk(r.from, r.to, formatRelative(r.finished_at)) : r.rolled_back ? tu.lastRolledBack(r.to, formatRelative(r.finished_at)) : tu.lastFailed(r.to, formatRelative(r.finished_at))}
        </p>
      )}
      {s.last_error && phase !== 'downloading' && (
        <div className={styles.lastError}>
          <p>{tu.checkFailed}</p>
          <Technical text={s.last_error} />
        </div>
      )}
    </footer>
  )
}

/** The settings in place: policy, hours, source; and switching them off. Each says when it is saved. */
function Settings({ s }: { s: UpdateStatus & { feature: NonNullable<UpdateStatus['feature']> } }) {
  const tf = t.server.features
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  return (
    <div className={styles.settings} id="update-settings" role="group" aria-label={tf.updatesSettings}>
      <div className={parts.fields}>
        {s.feature.settings.map((x) => (
          <Field key={x.key} s={x} onSave={(v) => updatesApi.configure({ settings: { [x.key]: v } })} />
        ))}
      </div>
      <p className={styles.settingsNote} data-tone="info">{t.server.updates.lookingNote}</p>
      {s.feature.state_detail && <p className={styles.settingsNote}>{s.feature.state_detail}</p>}
      {error && (
        <p className={styles.settingsNote} data-tone="down" role="alert">
          {error}
        </p>
      )}
      <div className={styles.settingsFoot}>
        <Button
          variant="ghost"
          size="sm"
          icon={<PowerOff size={14} />}
          busy={busy}
          onClick={() => {
            setBusy(true)
            setError('')
            updatesApi
              .configure({ enabled: false })
              .catch((e: unknown) => setError(clickError(e, t.server.updates.errors)))
              .finally(() => setBusy(false))
          }}
        >
          {t.server.updates.stopLooking}
        </Button>
      </div>
    </div>
  )
}

/* ---------- The installation, followed until the server is back ---------- */

function useElapsed(since: number, running: boolean) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!running) return
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(id)
  }, [running])
  return Math.max(0, now - since)
}

const order = ['asked', 'down', 'back'] as const

function InstallScreen({ i, onClose }: { i: Install; onClose: () => void }) {
  const ts = t.server.updates.screen
  const head = useId()
  const running = i.step === 'asked' || i.step === 'down'
  const elapsed = useElapsed(i.since, running)
  const late = running && elapsed > LATE_MS

  // Back in the new version: the new interface comes with a reload.
  useEffect(() => {
    if (i.step !== 'done') return
    const id = setTimeout(() => location.reload(), 2500)
    return () => clearTimeout(id)
  }, [i.step])

  const at = i.step === 'asked' ? 0 : i.step === 'down' ? 1 : 2
  const ended = i.step === 'rolled_back' || i.step === 'stuck'
  return (
    <Dialog labelledBy={head} onClose={running || i.step === 'done' ? () => {} : onClose} dismissable={false}>
      <div className={styles.screen} data-step={i.step}>
        <span className={styles.screenMark} aria-hidden="true">
          {i.step === 'done' ? <Check size={30} strokeWidth={2.2} /> : ended ? <CircleAlert size={30} strokeWidth={2} /> : <RefreshCcw size={28} strokeWidth={1.8} />}
        </span>
        <h2 id={head}>{i.step === 'done' ? ts.doneTitle(i.to) : i.step === 'rolled_back' ? ts.rolledBackTitle : i.step === 'stuck' ? ts.stuckTitle : ts.title(i.to)}</h2>

        {!ended && (
          <ol className={styles.steps}>
            {order.map((k, n) => (
              <li key={k} data-state={n < at || i.step === 'done' ? 'done' : n === at ? 'now' : 'next'} aria-current={n === at && running ? 'step' : undefined}>
                <span className={styles.stepDot} aria-hidden="true">
                  {(n < at || i.step === 'done') && <Check size={12} strokeWidth={3} />}
                </span>
                {ts.steps[k]}
              </li>
            ))}
          </ol>
        )}

        <p className={styles.screenText} role="status">
          {i.step === 'asked'
            ? ts.askedText
            : i.step === 'down'
              ? ts.downText
              : i.step === 'done'
                ? ts.doneText
                : i.step === 'rolled_back'
                  ? ts.rolledBackText(i.from)
                  : ts.stuckText}
        </p>
        {late && <p className={styles.late}>{ts.late}</p>}
        {(i.step === 'rolled_back' || i.step === 'stuck') && i.error && <Technical text={i.error} />}

        <footer>
          {running && <span className={`${styles.elapsed} tabular`}>{ts.elapsed(formatClock(Math.floor(elapsed / 1000)))}</span>}
          {i.step === 'done' && (
            <Button variant="contrast" onClick={() => location.reload()}>
              {ts.reload}
            </Button>
          )}
          {(ended || late) && (
            <Button variant={ended ? 'contrast' : 'ghost'} onClick={onClose}>
              {ts.close}
            </Button>
          )}
        </footer>
      </div>
    </Dialog>
  )
}

/* ---------- The apps the server hands out (ADR 0063) ---------- */

/** One line per app: the build devices get from here, and a newer one from the channel. */
function Apps({ apps }: { apps: AppUpdate[] }) {
  const ta = t.server.updates.apps
  return (
    <div className={styles.apps}>
      <h3>{ta.title}</h3>
      <p className={styles.appsHint}>{ta.hint}</p>
      <ul>
        {apps.map((a) => (
          <AppLine key={a.platform} a={a} />
        ))}
      </ul>
    </div>
  )
}

function AppLine({ a }: { a: AppUpdate }) {
  const ta = t.server.updates.apps
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const take = () => {
    setBusy(true)
    setError('')
    updatesApi
      .takeApp(a.platform)
      .catch((e: unknown) => setError(clickError(e, t.server.updates.errors)))
      .finally(() => setBusy(false))
  }
  const l = a.latest
  return (
    <li className={styles.app}>
      <div>
        <b>{a.name}</b>
        <span className={styles.appServed}>
          {a.served ? (a.served.source === 'channel' ? ta.servedChannel(a.served.version_name) : ta.servedPackage(a.served.version_name)) : ta.none}
        </span>
        {l && a.state === 'needs_server' && <span className={styles.appNote}>{ta.needsServer(l.version_name, l.min_server)}</span>}
        {l && a.state === 'available' && <span className={styles.appNote}>{ta.available(l.version_name, formatBytes(l.size_bytes))}</span>}
        {a.state === 'downloading' && <span className={styles.appNote}>{ta.taking(l?.version_name ?? '')}</span>}
        {a.error && <Technical text={a.error} />}
        {error && (
          <span className={styles.error} role="alert">
            {error}
          </span>
        )}
      </div>
      {l && a.state === 'available' && (
        <Button variant="secondary" icon={<CloudDownload size={16} />} busy={busy} onClick={take}>
          {ta.take(l.version_name)}
        </Button>
      )}
    </li>
  )
}

/* ---------- The badge beside the version, in the server's hero ---------- */

export function UpdateBadge() {
  const u = useUpdates()
  const tb = t.server.updates.badge
  if (u.state !== 'ok') return null
  const phase = phaseOf(u.data)
  if (phase === 'unmanaged' || phase === 'unavailable' || phase === 'off') return null
  const text = phase === 'current' ? tb.current : phase === 'available' ? tb.available(u.data.latest?.version ?? '') : tb.working
  return (
    <a className={styles.badge} data-phase={phase} href={`#${UPDATES_ANCHOR}`}>
      {phase === 'current' ? <Check size={13} strokeWidth={2.6} aria-hidden="true" /> : <Sparkles size={13} strokeWidth={2.2} aria-hidden="true" />}
      {text}
    </a>
  )
}
