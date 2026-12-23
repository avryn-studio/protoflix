import { ArrowRight, Check, CircleAlert, ScanSearch, Search } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { Link } from 'react-router-dom'
import { optional } from '../../api/resources/admin'
import { invalidate, useResource } from '../../api/store'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { Segmented } from '../../design/primitives/Segmented'
import { toast } from '../../design/primitives/toast'
import { formatBytes, formatClock, formatNumber, formatRelative, t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { titlePath } from '../../lib/routes'
import { pageTitle } from '../../lib/title'
import { ModuleOffNote } from '../admin/ModuleOffNote'
import { Meter, PageHeader, Pill } from '../admin/ui'
import styles from './QualityPage.module.css'
import { byKind, fileTitle, findingsResource, headline, maxFindings, qualityApi, qualityResource, said, worthReading } from './quality'
import type { QualityFile, QualityFinding, QualityKind, QualityOverview } from './quality'
import { qualityText } from './text'

/* Gestion › Contrôle qualité (ADR 0072). */

const moduleId = 'library.quality' // i18n-ignore: module id
/** Findings of a kind shown before the button that shows them all. */
const few = 5

export function QualityPage() {
  const tq = qualityText()
  const snap = useResource(qualityResource)
  const probe = optional(snap)
  const off = snap.error instanceof ApiError && snap.error.code === 'module_disabled'
  // Reached under Serveur, whose route sets the tab's title as it mounts: this one comes after it.
  const title = t.shell.nav.adminPage(tq.title)
  useEffect(() => {
    const later = setTimeout(() => (document.title = pageTitle(title)))
    return () => clearTimeout(later)
  }, [title])
  return (
    <>
      <PageHeader title={tq.title} description={tq.description} />
      {off ? (
        <ModuleOffNote id={moduleId} text={tq.off} />
      ) : probe.state === 'ok' ? (
        <>
          <Band ov={probe.data} />
          <Progress ov={probe.data} />
          <Findings ov={probe.data} />
          {probe.data.can_read && <Whole ov={probe.data} />}
        </>
      ) : (
        <p className={styles.note}>{probe.state === 'loading' ? tq.reading : probe.state === 'missing' ? tq.missing : tq.failed}</p>
      )}
    </>
  )
}

const refresh = () => {
  invalidate(qualityResource)
  invalidate(findingsResource)
}

/** One action at a time: its answer in a toast, then the page read again. */
function useAction() {
  const [busy, setBusy] = useState(false)
  const run = (f: () => Promise<unknown>, done?: string) => {
    setBusy(true)
    f()
      .then(
        () => done && toast(done),
        (e: unknown) => toast(errorText(e)),
      )
      .finally(() => {
        setBusy(false)
        refresh()
      })
  }
  return [busy, run] as const
}

function Band({ ov }: { ov: QualityOverview }) {
  const tq = qualityText()
  const h = headline(ov)
  const [Icon, title, text]: [LucideIcon, string, string] =
    h === 'found'
      ? [CircleAlert, tq.found(ov.open, formatNumber(ov.open)), tq.foundText]
      : h === 'empty'
        ? [ScanSearch, tq.empty, tq.emptyText]
        : h === 'first'
          ? [ScanSearch, tq.first, tq.firstText]
          : [Check, tq.good, tq.goodText(formatNumber(ov.files), ov.files)]
  return (
    <section className={styles.band} data-tone={h} aria-live="polite">
      <span className={styles.bandIcon} aria-hidden="true">
        <Icon size={28} strokeWidth={1.6} />
      </span>
      <div>
        <p className={styles.bandTitle}>{title}</p>
        <p className={styles.bandText}>{text}</p>
      </div>
    </section>
  )
}

function Progress({ ov }: { ov: QualityOverview }) {
  const tq = qualityText()
  const head = useId()
  const [busy, run] = useAction()
  const left = Math.max(0, ov.files - ov.checked)
  const facts: [string, string][] = [
    [tq.checked, tq.checkedOf(formatNumber(ov.checked), formatNumber(ov.files))],
    [tq.left, left > 0 ? formatNumber(left) : tq.none],
    [tq.last, ov.last_checked_at ? formatRelative(ov.last_checked_at) : tq.never],
  ]
  return (
    <section className={styles.section} aria-labelledby={head}>
      <header className={styles.sectionHead}>
        <h2 id={head}>{tq.check}</h2>
        <p>{tq.checkHint}</p>
      </header>
      <div className={styles.card}>
        {ov.can_read ? <Meter value={ov.files > 0 ? ov.checked / ov.files : 0} tone="success" label={tq.checked} /> : <p>{tq.noEngine}</p>}
        <p className={styles.muted}>
          {ov.pass.running ? tq.running : tq.idle}
          {ov.pass.file && <code className={styles.path}>{ov.pass.file}</code>}
        </p>
        <dl className={styles.facts}>
          {facts.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd className="tabular">{v}</dd>
            </div>
          ))}
        </dl>
        <Button size="sm" variant="subtle" busy={busy} disabled={ov.pass.running} onClick={() => run(qualityApi.check, tq.queued)}>
          {tq.now}
        </Button>
      </div>
    </section>
  )
}

function Findings({ ov }: { ov: QualityOverview }) {
  const tq = qualityText()
  const [ignored, setIgnored] = useState(false)
  const probe = optional(useResource(findingsResource, ignored))
  const items = probe.state === 'ok' ? probe.data.items : []
  return (
    <section className={styles.section} aria-label={tq.show}>
      <Segmented
        label={tq.show}
        value={ignored ? 'ignored' : 'open'}
        onChange={(v) => setIgnored(v === 'ignored')}
        options={[
          { id: 'open', label: tq.open, count: formatNumber(ov.open) },
          { id: 'ignored', label: tq.ignored, count: formatNumber(ov.ignored) },
        ]}
      />
      {probe.state === 'loading' && <p className={styles.note}>{tq.reading}</p>}
      {probe.state === 'failed' && <p className={styles.note}>{tq.failed}</p>}
      {probe.state === 'ok' && items.length === 0 && <p className={styles.note}>{ignored ? tq.nothingIgnored : tq.nothingOpen}</p>}
      {byKind(items).map((k) => (
        <Kind key={k.kind} kind={k.kind} items={k.items} reads={ov.reads} canRead={ov.can_read} />
      ))}
      {items.length >= maxFindings && <p className={styles.muted}>{tq.limit(formatNumber(maxFindings))}</p>}
    </section>
  )
}

function Kind({ kind, items, reads, canRead }: { kind: QualityKind; items: QualityFinding[]; reads: QualityFile[]; canRead: boolean }) {
  const tq = qualityText()
  const head = useId()
  const [all, setAll] = useState(false)
  const words = tq.kinds[kind]
  const shown = all ? items : items.slice(0, few)
  return (
    <section className={styles.kind} aria-labelledby={head}>
      <h2 id={head}>
        {words.title} <span className={styles.count}>{formatNumber(items.length)}</span>
      </h2>
      <p>{words.what}</p>
      <p className={styles.muted}>{words.todo}</p>
      <ul className={styles.list}>
        {shown.map((f) => (
          <Finding key={f.id} f={f} asked={reads.some((r) => r.id === f.file.id)} canRead={canRead} />
        ))}
      </ul>
      {shown.length < items.length && (
        <Button size="sm" variant="ghost" onClick={() => setAll(true)}>
          {tq.more(formatNumber(items.length))}
        </Button>
      )}
    </section>
  )
}

function Finding({ f, asked, canRead }: { f: QualityFinding; asked: boolean; canRead: boolean }) {
  const tq = qualityText()
  const [busy, run] = useAction()
  const { seen, proofs } = said(f)
  const name = fileTitle(f.file)
  return (
    <li className={styles.finding}>
      <div className={styles.main}>
        <p className={styles.name}>
          {name}
          <Pill tone={f.certainty === 'certain' ? 'danger' : 'warning'}>{f.certainty === 'certain' ? tq.certain : tq.suspected}</Pill>
        </p>
        <p>{seen}</p>
        {proofs.map((p) => (
          <p key={p} className={styles.muted}>
            {p}
          </p>
        ))}
        {f.evidence.message && (
          <p className={styles.muted}>
            {tq.message} <code>{f.evidence.message}</code>
          </p>
        )}
        {f.kind === 'duplicate' ? (
          <ul className={styles.copies}>
            {f.evidence.files?.map((c) => (
              <li key={c.file_id}>
                <code className={styles.path}>{c.path}</code>
                <span className={styles.muted}>
                  {[c.library, formatBytes(c.size_bytes), c.width ? `${c.width} × ${c.height}` : '', c.codec?.toUpperCase(), c.duration_ms ? formatClock(c.duration_ms / 1000) : ''].filter(Boolean).join(' · ')}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <code className={styles.path} title={f.file.path}>
            {f.file.library} · {f.file.path}
          </code>
        )}
      </div>
      <div className={styles.actions}>
        {canRead && worthReading(f) && !f.ignored_at && (
          <Button size="sm" variant="subtle" busy={busy} disabled={asked} aria-label={`${tq.readWhole} : ${name}`} onClick={() => run(() => qualityApi.read(f.file.id), tq.readAsked)}>
            {asked ? tq.waiting : tq.readWhole}
          </Button>
        )}
        {f.file.item_id && (
          <Link className={styles.link} to={titlePath(f.file.item_id)} aria-label={`${tq.openTitle} : ${name}`}>
            {tq.openTitle}
            <ArrowRight size={14} aria-hidden="true" />
          </Link>
        )}
        <Button
          size="sm"
          variant="ghost"
          disabled={busy}
          aria-label={`${f.ignored_at ? tq.restore : tq.ignore} : ${name}`}
          onClick={() => run(() => qualityApi.ignore(f.id, !f.ignored_at), f.ignored_at ? undefined : tq.ignoreDone)}
        >
          {f.ignored_at ? tq.restore : tq.ignore}
        </Button>
      </div>
    </li>
  )
}

/* ---------- Reading a file whole ---------- */

function Whole({ ov }: { ov: QualityOverview }) {
  const tq = qualityText()
  const head = useId()
  const [q, setQ] = useState('')
  const [answer, setAnswer] = useState<QualityFile[] | null>(null)
  const found = q.trim().length < 2 ? null : answer
  // Read again when a full read starts or ends: its result shows here.
  const reading = ov.reads.map((r) => r.id).join()
  useEffect(() => {
    const words = q.trim()
    if (words.length < 2) return
    const stop = new AbortController()
    const later = setTimeout(() => {
      qualityApi.files(words, stop.signal).then(
        (r) => setAnswer(r.items),
        (e: unknown) => !stop.signal.aborted && toast(errorText(e)),
      )
    }, 250)
    return () => {
      clearTimeout(later)
      stop.abort()
    }
  }, [q, reading])
  return (
    <section className={styles.section} aria-labelledby={head}>
      <header className={styles.sectionHead}>
        <h2 id={head}>{tq.whole}</h2>
        <p>{tq.wholeHint}</p>
      </header>
      <div className={styles.card}>
        {ov.reads.length > 0 && (
          <>
            <ul className={styles.files}>
              {ov.reads.map((r) => (
                <li key={r.id}>
                  <span className={styles.main}>
                    <b>{fileTitle(r)}</b>
                    <code className={styles.path}>{r.path}</code>
                  </span>
                  {r.read_progress == null ? (
                    <span className={styles.muted}>{tq.waiting}</span>
                  ) : (
                    <span className={styles.meter}>
                      <Meter value={r.read_progress} label={fileTitle(r)} />
                    </span>
                  )}
                </li>
              ))}
            </ul>
            <p className={styles.muted}>
              {tq.cancelHint} <Link to="/admin/taches">{tq.jobs}</Link>
            </p>
          </>
        )}
        <label className={styles.search}>
          <Search size={16} aria-hidden="true" />
          <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={tq.search} aria-label={tq.search} maxLength={200} />
        </label>
        {found?.length === 0 && <p className={styles.muted}>{tq.searchNone}</p>}
        {found && found.length > 0 && (
          <ul className={styles.files}>
            {found.map((r) => (
              <FileRow key={r.id} r={r} asked={ov.reads.some((x) => x.id === r.id)} />
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}

function FileRow({ r, asked }: { r: QualityFile; asked: boolean }) {
  const tq = qualityText()
  const [busy, run] = useAction()
  return (
    <li>
      <span className={styles.main}>
        <b>{fileTitle(r)}</b>
        <code className={styles.path}>{r.path}</code>
        {r.read_at && (
          <span className={styles.muted}>{r.read_errors > 0 ? tq.readBad(formatNumber(r.read_errors), formatRelative(r.read_at)) : tq.readClean(formatRelative(r.read_at))}</span>
        )}
      </span>
      <Button size="sm" variant="subtle" busy={busy} disabled={asked} aria-label={`${tq.readWhole} : ${fileTitle(r)}`} onClick={() => run(() => qualityApi.read(r.id), tq.readAsked)}>
        {asked ? tq.waiting : tq.readWhole}
      </Button>
    </li>
  )
}
