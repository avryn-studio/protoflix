import { ChevronDown, CircleAlert, CircleX, HardDrive, Info, Network, Pause, Play, ShieldAlert, ShieldCheck, ShieldOff, Database, Layers } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import type { CSSProperties } from 'react'
import { optional } from '../../api/resources/admin'
import { invalidate, useResource, useResourceIf } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { toast } from '../../design/primitives/toast'
import { formatBytes, formatNumber, formatRelative, t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { pageTitle } from '../../lib/title'
import styles from './GuardianPage.module.css'
import {
  diskOrder,
  freeShare,
  guardianApi,
  guardianLossResource,
  guardianResource,
  headline,
  isReadOnly,
  smartNeedsSetup,
  smartState,
} from './guardian'
import type { GuardianDisk, GuardianEvent, GuardianLossWork, GuardianOverview } from './guardian'
import { ConfirmActions, Meter, PageHeader, Pill } from './ui'

/* Gestion › Gardien de la bibliothèque (ADR 0032). */

export function GuardianPage() {
  const tg = t.server.guardian
  const probe = optional(useResource(guardianResource))
  // Reached under Serveur (serveur/gardien), whose route sets the tab's title as it mounts: this one
  // comes after it. A route of its own would cost the first load its name (ADR 0032).
  const title = t.shell.nav.adminPage(tg.title)
  useEffect(() => {
    const later = setTimeout(() => (document.title = pageTitle(title)))
    return () => clearTimeout(later)
  }, [title])
  return (
    <>
      <PageHeader title={tg.title} description={tg.description} />
      {probe.state === 'loading' && <p className={styles.wait}>{tg.reading}</p>}
      {probe.state === 'missing' && <p className={styles.wait}>{tg.missing}</p>}
      {probe.state === 'failed' && <p className={styles.wait}>{tg.failed}</p>}
      {probe.state === 'ok' && <Guardian ov={probe.data} />}
    </>
  )
}

function failToast(e: unknown) {
  toast(e instanceof ApiError ? e.message : t.server.guardian.failed)
}

function Guardian({ ov }: { ov: GuardianOverview }) {
  return (
    <>
      <Band ov={ov} />
      {ov.alerts.length > 0 && <Alerts alerts={ov.alerts} />}
      <Checksums ov={ov} />
      <Disks ov={ov} />
      <Recent events={ov.recent} />
    </>
  )
}

/* ---------- The band: one sentence for the whole library ---------- */

function Band({ ov }: { ov: GuardianOverview }) {
  const tg = t.server.guardian
  const h = headline(ov)
  let tone: 'ok' | 'warn' | 'down' | 'calm' = 'ok'
  let Icon: LucideIcon = ShieldCheck
  let title = tg.allGood
  let text = ''
  switch (h.kind) {
    case 'critical':
      ;[tone, Icon, title, text] = ['down', ShieldAlert, tg.critical(h.count), tg.alertsText]
      break
    case 'warnings':
      ;[tone, Icon, title, text] = ['warn', ShieldAlert, tg.warnings(h.count), tg.alertsText]
      break
    case 'off':
      ;[tone, Icon, title, text] = ['calm', ShieldOff, tg.off, tg.offText]
      break
    case 'empty':
      ;[tone, Icon, title, text] = ['calm', ShieldCheck, tg.nothingYet, tg.nothingYetText]
      break
    case 'first_read':
      ;[tone, Icon, title, text] = ['calm', ShieldCheck, tg.firstRead, tg.firstReadText(`${formatNumber(h.share * 100)} %`, formatBytes(h.leftBytes))]
      break
    case 'good':
      text = tg.allGoodText(h.files, formatNumber(h.files))
  }
  return (
    <section className={styles.band} data-tone={tone} aria-live="polite">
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

/* ---------- Alerts ---------- */

const severityIcon: Record<string, LucideIcon> = { critical: CircleX, warning: CircleAlert, info: Info }

/** Alerts whose technical detail says more than their explanation: the error, the space, the counters. */
const technical = new Set(['unreadable', 'low_space', 'smart_degrading', 'io_errors']) // i18n-ignore: event kinds

function Alerts({ alerts }: { alerts: GuardianEvent[] }) {
  const tg = t.server.guardian
  const head = useId()
  return (
    <section className={styles.section} aria-labelledby={head}>
      <header className={styles.sectionHead}>
        <h2 id={head}>{tg.alerts}</h2>
        <p>{tg.alertsHint}</p>
      </header>
      <ul className={styles.alerts}>
        {alerts.map((a, i) => (
          <Alert key={a.id} a={a} order={i} />
        ))}
      </ul>
    </section>
  )
}

function Alert({ a, order }: { a: GuardianEvent; order: number }) {
  const tg = t.server.guardian
  const k = tg.kinds[a.kind] ?? { title: a.kind, what: '' }
  const Icon = severityIcon[a.severity] ?? Info
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const run = (f: () => Promise<unknown>, done?: string) => {
    setBusy(true)
    f()
      .then(() => {
        if (done) toast(done)
        invalidate(guardianResource)
      }, failToast)
      .finally(() => setBusy(false))
  }
  return (
    <li className={styles.alert} data-severity={a.severity} style={{ '--i': order } as CSSProperties}>
      <span className={styles.alertIcon} aria-hidden="true">
        <Icon size={18} strokeWidth={2} />
      </span>
      <div className={styles.alertMain}>
        <p className={styles.alertTitle}>
          {k.title}
          <span className={styles.when}>{formatRelative(a.at)}</span>
        </p>
        {(a.path || a.disk_label) && <code className={styles.path}>{a.path || a.disk_label}</code>}
        <p className={styles.alertWhat}>{k.what}</p>
        {a.detail && technical.has(a.kind) && <p className={styles.detail}>{a.detail}</p>}
        {asking && <p className={styles.alertWhat}>{tg.acceptConfirm}</p>}
      </div>
      <div className={styles.alertActions}>
        {a.kind === 'corrupted' && a.file_id && !asking && (
          <Button size="sm" variant="subtle" disabled={busy} onClick={() => setAsking(true)}>
            {tg.accept}
          </Button>
        )}
        {asking && a.file_id && (
          <ConfirmActions
            confirm={tg.accept}
            onConfirm={() => {
              setAsking(false)
              run(() => guardianApi.accept(a.file_id!), tg.acceptDone)
            }}
            onCancel={() => setAsking(false)}
          />
        )}
        {!asking && (
          <Button size="sm" variant="ghost" busy={busy} onClick={() => run(() => guardianApi.acknowledge(a.id))}>
            {tg.seen}
          </Button>
        )}
      </div>
    </li>
  )
}

/* ---------- Checksums ---------- */

function Checksums({ ov }: { ov: GuardianOverview }) {
  const tg = t.server.guardian
  const c = ov.checksums
  const head = useId()
  const [busy, setBusy] = useState(false)
  const share = c.bytes > 0 ? c.hashed_bytes / c.bytes : c.files > 0 ? c.hashed / c.files : 0
  const pass = c.pass
  const verify = () => {
    setBusy(true)
    guardianApi
      .verify()
      .then(() => toast(tg.readQueued), failToast)
      .finally(() => setBusy(false))
  }
  const facts: [string, string][] = [
    [tg.hashed, tg.hashedOf(formatNumber(c.hashed), formatNumber(c.files))],
    [tg.due, c.due > 0 ? `${formatNumber(c.due)} · ${formatBytes(c.due_bytes)}` : tg.dueNone],
    [tg.lastRead, c.last_verified_at ? formatRelative(c.last_verified_at) : tg.never],
    [tg.problems, c.mismatch + c.unreadable > 0 ? formatNumber(c.mismatch + c.unreadable) : tg.noProblem],
  ]
  return (
    <section className={styles.section} aria-labelledby={head}>
      <header className={styles.sectionHead}>
        <h2 id={head}>{tg.sums}</h2>
        <p>{tg.sumsHint(c.rate_mib, c.verify_days)}</p>
      </header>
      <div className={styles.card}>
        <div className={styles.progress}>
          <Meter value={share} tone={c.mismatch + c.unreadable > 0 ? 'danger' : 'success'} label={tg.sums} />
          <span className={styles.passState} data-state={pass.paused ? 'paused' : pass.running ? 'running' : 'idle'}>
            {pass.paused ? <Pause size={14} aria-hidden="true" /> : pass.running ? <Play size={14} aria-hidden="true" /> : null}
            {pass.paused ? tg.paused : pass.running ? `${tg.running} · ${formatBytes(pass.read_bytes)}` : tg.idle}
          </span>
        </div>
        <dl className={styles.facts}>
          {facts.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd className="tabular">{v}</dd>
            </div>
          ))}
        </dl>
        {c.enabled && (
          <Button size="sm" variant="subtle" busy={busy} disabled={pass.running} onClick={verify}>
            {tg.readNow}
          </Button>
        )}
      </div>
    </section>
  )
}

/* ---------- Disks ---------- */

const kindIcon: Record<string, LucideIcon> = { disk: HardDrive, volume: Layers, network: Network }

function Disks({ ov }: { ov: GuardianOverview }) {
  const tg = t.server.guardian
  const head = useId()
  const disks = [...ov.disks].sort(diskOrder)
  return (
    <section className={styles.section} aria-labelledby={head}>
      <header className={styles.sectionHead}>
        <h2 id={head}>{tg.disks}</h2>
        <p>{tg.disksHint}</p>
      </header>
      {disks.length === 0 && <p className={styles.wait}>{tg.noDisk}</p>}
      {smartNeedsSetup(disks) && (
        <p className={styles.note}>
          <Info size={15} aria-hidden="true" /> {tg.smartSetup}
          {ov.smart_dir && <code className={styles.path}>{ov.smart_dir}</code>}
        </p>
      )}
      <ul className={styles.disks}>
        {disks.map((d, i) => (
          <Disk key={d.id} d={d} order={i} />
        ))}
      </ul>
    </section>
  )
}

function Disk({ d, order }: { d: GuardianDisk; order: number }) {
  const tg = t.server.guardian
  const Icon = d.server_data && d.sources.length === 0 ? Database : (kindIcon[d.kind] ?? HardDrive)
  const space = freeShare(d)
  const ro = isReadOnly(d)
  const smart = smartState(d)
  const s = d.health.smart
  const low = space !== null && space.share < 0.1
  const facts = [
    d.kind === 'disk' ? (d.health.rotational ? tg.rotational : tg.solid) : (tg.kind[d.kind] ?? d.kind),
    d.health.size_bytes ? formatBytes(d.health.size_bytes) : '',
    tg.sources(d.sources.length),
  ].filter(Boolean)
  return (
    <li className={styles.disk} data-state={d.state} data-alert={d.alerts > 0 || undefined} style={{ '--i': order } as CSSProperties}>
      <header className={styles.diskHead}>
        <span className={styles.diskIcon} aria-hidden="true">
          <Icon size={20} strokeWidth={1.7} />
        </span>
        <div className={styles.diskName}>
          <b>{d.label}</b>
          <span>{facts.join(' · ')}</span>
        </div>
        <span className={styles.pills}>
          <Pill tone={d.state === 'absent' ? 'danger' : 'success'} dot>
            {d.state === 'absent' ? tg.absent : tg.present}
          </Pill>
          {ro && <Pill tone="danger">{tg.readOnly}</Pill>}
          {d.redundant && <Pill tone="info">{tg.redundant}</Pill>}
          {d.server_data && <Pill tone="neutral">{tg.serverData}</Pill>}
        </span>
      </header>

      {d.health.volumes.map((v) => (
        <div key={v.mount_point} className={styles.volume}>
          <code className={styles.path} title={v.device}>
            {v.mount_point}
            {v.fs_type ? ` · ${v.fs_type}` : ''}
          </code>
          {v.free_bytes != null && v.total_bytes ? (
            <>
              <Meter value={1 - v.free_bytes / v.total_bytes} label={v.mount_point} />
              <span className={low ? styles.lowText : styles.muted}>{tg.freeOf(formatBytes(v.free_bytes), formatBytes(v.total_bytes))}</span>
            </>
          ) : null}
        </div>
      ))}
      {d.kind === 'volume' && <p className={styles.muted}>{tg.unknownDisks}</p>}

      {smart !== 'none' && (
        <p className={styles.smart} data-state={smart}>
          <b>{tg.smart}</b>{' '}
          {smart === 'ok'
            ? tg.smartOk
            : smart === 'failing'
              ? tg.smartFailing
              : smart === 'unavailable'
                ? tg.smartUnavailable(s?.unavailable ?? '')
                : tg.smartNotRead}
          {s && smart !== 'unavailable' && (
            <span className={styles.muted}>
              {' · '}
              {[
                tg.smartFacts(s.temperature_c != null ? tg.temperature(s.temperature_c) : '', s.power_on_hours != null ? tg.powerOn(formatNumber(s.power_on_hours)) : ''),
                s.reallocated ? tg.sectors(s.reallocated) : '',
              ]
                .filter(Boolean)
                .join(' · ')}
            </span>
          )}
          {d.health.io_errors ? <span className={styles.muted}>{` · ${tg.ioErrors(d.health.io_errors)}`}</span> : null}
        </p>
      )}

      <Loss d={d} />
    </li>
  )
}

function Loss({ d }: { d: GuardianDisk }) {
  const tg = t.server.guardian
  const l = d.loss
  const [open, setOpen] = useState(false)
  const list = useId()
  const hit = l.lost + l.weakened + l.other_files > 0
  return (
    <div className={styles.loss} data-hit={hit || undefined}>
      <p className={styles.lossHead}>{tg.ifDies}</p>
      {l.files === 0 ? (
        <p className={styles.muted}>{tg.empty}</p>
      ) : (
        <ul className={styles.lossCounts}>
          <li data-tone={l.lost > 0 ? 'down' : 'ok'}>
            <b>{tg.lost(l.lost)}</b>
            {l.lost > 0 && <span className={styles.muted}> · {formatBytes(l.lost_bytes)}</span>}
          </li>
          {l.weakened > 0 && <li data-tone="warn">{tg.weakened(l.weakened)}</li>}
          {l.protected > 0 && <li data-tone="ok">{tg.protectedCount(l.protected)}</li>}
          {l.other_files > 0 && <li data-tone="warn">{tg.others(l.other_files, formatBytes(l.other_bytes))}</li>}
          {!hit && <li data-tone="ok">{tg.safe}</li>}
        </ul>
      )}
      {l.lost + l.weakened > 0 && (
        <>
          <button type="button" className={styles.toggle} aria-expanded={open} aria-controls={list} onClick={() => setOpen(!open)}>
            <ChevronDown size={15} aria-hidden="true" data-open={open || undefined} />
            {open ? tg.hideList : tg.showList}
          </button>
          <div id={list}>{open && <LossList disk={d.id} />}</div>
        </>
      )}
    </div>
  )
}

function LossList({ disk }: { disk: string }) {
  const tg = t.server.guardian
  const snap = optional(useResourceIf(true, guardianLossResource, disk))
  if (snap.state === 'loading') return <p className={styles.muted}>{tg.loadingList}</p>
  if (snap.state !== 'ok') return <p className={styles.muted}>{tg.failed}</p>
  const work = (w: GuardianLossWork, weakened: boolean) => (
    <li key={w.item_id}>
      <span>
        {w.title}
        {w.year ? ` (${w.year})` : ''}
      </span>
      <span className={styles.muted}>
        {w.kind === 'series' ? tg.episodes(weakened ? w.weakened : w.lost, w.on_disk) : ''}
        {w.kind === 'series' ? ' · ' : ''}
        {formatBytes(w.bytes)}
      </span>
    </li>
  )
  return (
    <div className={styles.lossLists}>
      {snap.data.lost_works.length > 0 && (
        <div>
          <p className={styles.lossHead}>{tg.lostList}</p>
          <ul className={styles.works}>{snap.data.lost_works.map((w) => work(w, false))}</ul>
        </div>
      )}
      {snap.data.weakened_works.length > 0 && (
        <div>
          <p className={styles.lossHead}>{tg.weakenedList}</p>
          <ul className={styles.works}>{snap.data.weakened_works.map((w) => work(w, true))}</ul>
        </div>
      )}
    </div>
  )
}

/* ---------- Latest events ---------- */

function Recent({ events }: { events: GuardianEvent[] }) {
  const tg = t.server.guardian
  const head = useId()
  return (
    <section className={styles.section} aria-labelledby={head}>
      <header className={styles.sectionHead}>
        <h2 id={head}>{tg.recent}</h2>
      </header>
      {events.length === 0 ? (
        <p className={styles.wait}>{tg.noEvent}</p>
      ) : (
        <ul className={styles.recent}>
          {events.map((e) => (
            <li key={e.id} data-severity={e.severity}>
              <span className={styles.dot} aria-hidden="true" />
              <span>{tg.kinds[e.kind]?.title ?? e.kind}</span>
              <code className={styles.path}>{e.path || e.disk_label}</code>
              <span className={styles.muted}>
                {e.resolved_at ? `${tg.resolved} · ` : ''}
                {formatRelative(e.at)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
