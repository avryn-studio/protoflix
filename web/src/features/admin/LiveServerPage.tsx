import { ArrowRight, Captions, Check, CircleAlert, CircleX, Cpu, Database, DownloadCloud, Film, HardDrive, Image, MonitorCog, Network, Server, ShieldCheck, Workflow } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { useState } from 'react'
import { optional, serverReportResource, transcodeApi, transcodeSettingsResource } from '../../api/resources/admin'
import { errorText } from '../../api/errors'
import { useResource } from '../../api/store'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { formatBytes, formatUptime, t } from '../../i18n'
import { hardwareOf } from './format'
import styles from './LiveServerPage.module.css'
import { KeepUpSetting } from './KeepUpSetting'
import { PlaybackFirstSetting } from './PlaybackFirstSetting'
import { ReleaseAheadSetting } from './ReleaseAheadSetting'
import { ServerLanguage } from './ServerLanguage'
import { ServerName } from './ServerName'
import { TranscodeChains } from './TranscodeChains'
import { DeviceRefusals } from './DeviceRefusals'
import { PowerModes } from './PowerModes'
import { refreshTranscoding } from './transcodeRefresh'
import { UpdateBadge, UpdatePanel } from './UpdatePanel'
import { PageHeader } from './ui'

/* Shape of GET /api/v1/admin/server (schema ServerHealth). */
type Storage = {
  id: string
  label: string
  path: string
  used_bytes: number
  free_bytes?: number
  total_bytes?: number
  quota_bytes: number | null
  note?: string
}
type Report = {
  version: string
  build: string
  uptime_ms: number
  os: string
  arch: string
  cpus: number
  go_version: string
  engine: { name: string; version?: string; state: 'ok' | 'missing' | 'broken'; path?: string }
  database: { name: string; version?: string; state: 'ok' | 'down' }
  /** `hardware`: the encoder of the hardware chain, tried at start-up; absent without one. */
  encoding: { software: 'available' | 'unavailable' | 'no_engine'; hardware?: string }
  accel: unknown[]
  storage: Storage[]
}

const osLabel: Record<string, string> = { linux: 'Linux', windows: 'Windows', darwin: 'macOS', freebsd: 'FreeBSD' }
const storeIcon: Record<string, LucideIcon> = { data: Database, artwork: Image, subtitles: Captions, transcode: Film, downloads: DownloadCloud }

type Tone = 'ok' | 'warn' | 'down'
const toneIcon: Record<Tone, LucideIcon> = { ok: Check, warn: CircleAlert, down: CircleX }

function Pillar({ icon: Icon, title, value, full, state, tone, text, order }: { icon: LucideIcon; title: string; value: string; full?: string; state: string; tone: Tone; text: string; order: number }) {
  const T = toneIcon[tone]
  return (
    <article className={styles.pillar} data-tone={tone} style={{ '--i': order } as CSSProperties}>
      <header>
        <span className={styles.pillarIcon} aria-hidden="true">
          <Icon size={18} strokeWidth={1.8} />
        </span>
        <span className={styles.pillarState}>
          <T size={13} strokeWidth={2.6} aria-hidden="true" /> {state}
        </span>
      </header>
      <h3>{title}</h3>
      <p className={styles.pillarValue} title={full}>
        {value}
      </p>
      <p className={styles.pillarText}>{text}</p>
    </article>
  )
}

/** The administrator's choice of hybrid conversions; shown only where the card can take them. Off by default. */
function HybridSetting() {
  const tl = t.server.machine.live
  const set = useResource(transcodeSettingsResource).data
  const [busy, setBusy] = useState(false)
  if (!set?.hybrid_available) return null
  const change = async (on: boolean) => {
    setBusy(true)
    try {
      await transcodeApi.setHybrid(on)
      refreshTranscoding()
      toast(tl.hybridSaved(on))
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <label className={styles.setting}>
      <span>
        <b>{tl.hybridTitle}</b>
        <small>{tl.hybridText}</small>
      </span>
      <Switch checked={set.hybrid_decode} disabled={busy} onChange={change} />
    </label>
  )
}

function Store({ s, order }: { s: Storage; order: number }) {
  // Its label and note come from the server, in the account's language.
  const Icon = storeIcon[s.id] ?? HardDrive
  const total = s.total_bytes ?? 0
  const free = s.free_bytes ?? 0
  // The disk as three parts: what ProtoFlix keeps here, the rest of the disk, free space.
  const mine = total ? Math.min(1, s.used_bytes / total) : 0
  const others = total ? Math.max(0, (total - free) / total - mine) : 0
  const low = total > 0 && free / total < 0.1
  const tl = t.server.machine.live
  return (
    <li className={styles.store} style={{ '--i': order } as CSSProperties} data-low={low || undefined}>
      <span className={styles.storeIcon} aria-hidden="true">
        <Icon size={17} strokeWidth={1.8} />
      </span>
      <div className={styles.storeMain}>
        <div className={styles.storeHead}>
          <b>{s.label}</b>
          <span className="tabular">{formatBytes(s.used_bytes)}</span>
        </div>
        <code className={styles.path} title={s.path}>
          {s.path}
        </code>
        {s.quota_bytes ? (
          <>
            <span className={styles.disk} aria-hidden="true">
              <span className={styles.mine} style={{ width: `${Math.min(100, (s.used_bytes / s.quota_bytes) * 100)}%` }} />
            </span>
            <span className={styles.storeNote}>
              {tl.quota(formatBytes(s.quota_bytes))} · {s.note}
            </span>
          </>
        ) : (
          <>
            {total > 0 && (
              <span className={styles.disk} role="img" aria-label={tl.freeOf(formatBytes(free), formatBytes(total))}>
                <span className={styles.mine} style={{ width: `${Math.max(mine > 0 ? 0.6 : 0, mine * 100)}%` }} />
                <span className={styles.others} style={{ width: `${others * 100}%` }} />
              </span>
            )}
            <span className={styles.storeNote}>
              {total > 0 && (
                <span className={low ? styles.lowText : undefined}>
                  {tl.freeOnDisk(formatBytes(free), formatBytes(total))}
                </span>
              )}
              {total > 0 && s.note ? ' · ' : ''}
              {s.note}
            </span>
          </>
        )}
      </div>
    </li>
  )
}

/** The server page on a real server: measured facts only. */
export function LiveServerPage() {
  const probe = optional(useResource(serverReportResource)) as ReturnType<typeof optional<Report>>
  const tl = t.server.machine.live

  return (
    <>
      <PageHeader title={t.server.machine.title} description={tl.description} />

      {/* Who the server is, before what it runs on. */}
      <ServerName />

      {probe.state === 'loading' && <p className={styles.wait}>{tl.reading}</p>}
      {(probe.state === 'missing' || probe.state === 'failed') && (
        <p className={styles.wait}>
          {probe.state === 'missing' ? tl.missing : tl.failed}
        </p>
      )}

      {probe.state === 'ok' ? <ServerReport r={probe.data} /> : probe.state !== 'loading' && <UpdatePanel />}

      <PlaybackFirstSetting />
      <KeepUpSetting />
      {/* The power mode first (ADR 0062); every detail under it, whose change makes it custom. */}
      <PowerModes>
        <HybridSetting />
        <ReleaseAheadSetting />
        <TranscodeChains />
      </PowerModes>
      <DeviceRefusals />
      <ServerLanguage />
    </>
  )
}

function ServerReport({ r }: { r: Report }) {
  const engineTone: Tone = r.engine.state === 'ok' ? 'ok' : r.engine.state === 'missing' ? 'warn' : 'down'
  const hw = hardwareOf(r.encoding.hardware)
  const tm = t.server.machine
  const tl = tm.live
  const encTone: Tone = r.encoding.software === 'available' ? 'ok' : r.encoding.software === 'no_engine' ? 'warn' : 'down'
  const facts: [string, string][] = [
    [tl.system, `${osLabel[r.os] ?? r.os} · ${r.arch}`],
    [tm.processor, tl.logicalCores(r.cpus)],
    [tm.build, r.build || '—'],
    ['Go', r.go_version.replace(/^go/, '')], // i18n-ignore: language name
  ]

  return (
    <>
      <section className={styles.hero} aria-label={tl.identity}>
        <span className={styles.heroGlow} aria-hidden="true" />
        <span className={styles.machine} aria-hidden="true">
          <Server size={30} strokeWidth={1.4} />
          <span className={styles.pulse} />
        </span>
        <div className={styles.heroText}>
          <p className={styles.version}>
            {t.common.brand} <span className="tabular">{r.version}</span>
          </p>
          <p className={styles.uptime}>
            <span className={styles.liveDot} aria-hidden="true" />
            {tm.upSince(formatUptime(r.uptime_ms))}
            <UpdateBadge />
          </p>
        </div>
        <dl className={styles.facts}>
          {facts.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      </section>

      <UpdatePanel />

      <section className={styles.section} aria-labelledby="engine">
        <header className={styles.sectionHead}>
          <h2 id="engine">{tl.playback}</h2>
          <p>{tl.playbackHint}</p>
        </header>
        <div className={styles.pillars}>
          <Pillar
            icon={Workflow}
            title={tm.mediaEngine}
            value={r.engine.state === 'ok' ? `${r.engine.name} ${(r.engine.version ?? '').split('-')[0]}` : r.engine.name}
            full={r.engine.version}
            state={r.engine.state === 'ok' ? tl.engineOk : r.engine.state === 'missing' ? tl.engineMissing : tl.engineBroken}
            tone={engineTone}
            text={
              r.engine.state === 'ok' ? tl.engineOkText : r.engine.state === 'missing' ? tl.engineMissingText : tl.engineBrokenText(r.engine.path ?? 'FFmpeg')
            }
            order={0}
          />
          {hw ? (
            <Pillar
              icon={Cpu}
              title={tl.videoConversion}
              value={tl.hardware(hw.name)}
              full={r.encoding.hardware}
              state={tl.active}
              tone="ok"
              text={`${tl.hardwareText(hw.what)}${r.encoding.software === 'available' ? tl.softwareFallback : ''}`}
              order={1}
            />
          ) : (
            <Pillar
              icon={Cpu}
              title={tl.videoConversion}
              value={tl.software}
              state={r.encoding.software === 'available' ? tl.available : r.encoding.software === 'no_engine' ? tl.noEngine : tl.unavailable}
              tone={encTone}
              text={
                r.encoding.software === 'available' ? tl.softwareOk : r.encoding.software === 'no_engine' ? tl.softwareNoEngine : tl.softwareFailed
              }
              order={1}
            />
          )}
          <Pillar
            icon={Database}
            title={tm.database}
            value={`${r.database.name} ${r.database.version ?? ''}`}
            state={r.database.state === 'ok' ? tl.dbOk : tl.dbDown}
            tone={r.database.state === 'ok' ? 'ok' : 'down'}
            text={tl.dbText}
            order={2}
          />
        </div>


        {/* With a hardware chain, the video conversion card above names it already: the band is for the other case. */}
        {!hw && (
          <div className={styles.accel}>
            <span className={styles.accelIcon} aria-hidden="true">
              <MonitorCog size={20} strokeWidth={1.7} />
            </span>
            <div>
              <b>{r.accel.length ? tl.accelCount(r.accel.length) : tl.noAccel}</b>
              <p>{tl.noAccelText}</p>
            </div>
          </div>
        )}
      </section>

      <section className={styles.section} aria-labelledby="storage">
        <header className={styles.sectionHead}>
          <h2 id="storage">{tl.storage}</h2>
          <p>{tl.storageHint}</p>
        </header>
        <div className={styles.legend} aria-hidden="true">
          <span>
            <i className={styles.mine} /> {t.common.brand}
          </span>
          <span>
            <i className={styles.others} /> {tl.restOfDisk}
          </span>
          <span>
            <i /> {tl.free}
          </span>
        </div>
        <ul className={styles.stores}>
          {r.storage.map((s, i) => (
            <Store key={s.id} s={s} order={i} />
          ))}
        </ul>
        <Link className={styles.guardianLink} to="/admin/serveur/gardien">
          <ShieldCheck size={16} aria-hidden="true" />
          {tl.guardianLink}
          <ArrowRight size={15} aria-hidden="true" />
        </Link>
        <Link className={styles.guardianLink} to="/admin/serveur/erreurs">
          <CircleAlert size={16} aria-hidden="true" />
          {tl.errorsLink}
          <ArrowRight size={15} aria-hidden="true" />
        </Link>
        <Link className={styles.guardianLink} to="/admin/serveur/workers">
          <Network size={16} aria-hidden="true" />
          {tl.workersLink}
          <ArrowRight size={15} aria-hidden="true" />
        </Link>
      </section>
    </>
  )
}
