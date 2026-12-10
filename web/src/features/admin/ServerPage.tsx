import { Check, CircleAlert, CircleX, Cpu, Database, Film, HardDrive, MemoryStick, MonitorCog, Server } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import type { CSSProperties } from 'react'
import { health } from '../../data/mock'
import type { ServerHealth } from '../../data/types'
import { formatNumber, t } from '../../i18n'
import { useTicker } from '../../lib/motion'
import { useServerSession } from '../../lib/serverSession'
import { useParams } from 'react-router-dom'
import { GuardianPage } from './GuardianPage'
import { ErrorsPage } from './ErrorsPage'
import { WorkersPage } from './WorkersPage'
import { LiveServerPage } from './LiveServerPage'
import styles from './ServerPage.module.css'
import { supportMeta } from './status'
import { Meter, PageHeader, Pill } from './ui'


/** Small, bounded drift around the reported value so the gauges read as live. */
function drift(base: number, tick: number, seed: number, spread = 0.06) {
  const v = base + Math.sin(tick * 0.9 + seed) * spread + Math.sin(tick * 2.3 + seed * 3) * spread * 0.4
  return Math.max(0.02, Math.min(0.98, v))
}

function Gauge({
  icon: Icon,
  label,
  value,
  detail,
  order,
}: {
  icon: LucideIcon
  label: string
  value: number
  detail: string
  order: number
}) {
  const pct = Math.round(value * 100)
  const tone = pct >= 90 ? 'danger' : pct >= 75 ? 'warning' : 'ok'
  const r = 34
  const c = 2 * Math.PI * r
  return (
    <div className={styles.gauge} data-tone={tone} style={{ '--i': order } as CSSProperties}>
      <svg className={styles.ring} viewBox="0 0 80 80" aria-hidden="true">
        <circle className={styles.ringTrack} cx="40" cy="40" r={r} />
        <circle className={styles.ringFill} cx="40" cy="40" r={r} strokeDasharray={c} strokeDashoffset={c * (1 - value)} />
      </svg>
      <span className={styles.ringValue}>
        <span className="tabular">{pct}</span>
        <small>%</small>
      </span>
      <div className={styles.gaugeText}>
        <span className={styles.gaugeLabel}>
          <Icon size={14} aria-hidden="true" />
          {label}
        </span>
        <span className={styles.gaugeDetail}>{detail}</span>
      </div>
    </div>
  )
}

const depIcon: Record<ServerHealth['dependencies'][number]['state'], LucideIcon> = {
  ok: Check,
  degraded: CircleAlert,
  down: CircleX,
}

/** The server page: measured facts on a real server, the demo otherwise. */
export function ServerPage() {
  const session = useServerSession()
  const sub = useParams()['*']
  const live = session.state === 'signed_in' && session.me.role === 'admin'
  // Gestion › Serveur › Gardien de la bibliothèque (ADR 0032): a real server's only.
  if (sub === 'gardien' && live) return <GuardianPage />
  // Gestion › Serveur › Erreurs récentes (ADR 0053): a real server's only.
  if (sub === 'erreurs' && live) return <ErrorsPage />
  // Gestion › Serveur › Workers distants (ADR 0020): a real server's only.
  if (sub === 'workers' && live) return <WorkersPage />
  return live ? <LiveServerPage /> : <DemoServerPage />
}

function DemoServerPage() {
  const tick = useTicker(2000)
  const cpu = drift(health.cpu.load, tick, 1)
  const mem = drift(health.memory.usedGb / health.memory.totalGb, tick, 4, 0.015)
  const gpu = health.gpu ? drift(health.gpu.load, tick, 7, 0.08) : 0
  const issues = health.dependencies.filter((d) => d.state !== 'ok').length
  const tm = t.server.machine
  const td = tm.demo
  const gb = t.units.bytes[3]

  const facts: [string, string][] = [
    [tm.build, health.build],
    [tm.mediaEngine, `FFmpeg ${health.ffmpeg}`],
    [tm.database, health.database],
  ]

  return (
    <>
      <PageHeader
        title={tm.title}
        description={td.description}
      />

      {/* Identity and live load, side by side. */}
      <section className={styles.identity} aria-label={td.identity}>
        <div className={styles.who}>
          <span className={styles.machine} aria-hidden="true">
            <Server size={26} strokeWidth={1.5} />
            <span className={styles.pulse} />
          </span>
          <div className={styles.whoText}>
            <p className={styles.version}>
              {t.common.brand} <span className="tabular">{health.version}</span>
            </p>
            <p className={styles.uptime}>
              <span className={styles.liveDot} aria-hidden="true" />
              {tm.upSince(health.uptime)}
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
        </div>

        <div className={styles.gauges}>
          <Gauge icon={Cpu} label={tm.processor} value={cpu} detail={td.cores(health.cpu.model, health.cpu.cores)} order={0} />
          <Gauge
            icon={MemoryStick}
            label={td.memory}
            value={mem}
            detail={`${formatNumber(mem * health.memory.totalGb, 1)} / ${health.memory.totalGb} ${gb}`}
            order={1}
          />
          {/* i18n-ignore: technical name */}
          {health.gpu && <Gauge icon={MonitorCog} label="GPU" value={gpu} detail={health.gpu.model} order={2} />}
        </div>
      </section>

      {/* Hardware acceleration: each backend with its proof level and codecs. */}
      <section className={styles.section}>
        <header className={styles.sectionHead}>
          <h2>{td.accel}</h2>
          <p>{td.accelHint}</p>
        </header>
        <ul className={styles.accel}>
          {health.accel.map((a, i) => {
            const lvl = supportMeta(a.level)
            return (
              <li key={a.id} className={styles.backend} data-level={a.level} style={{ '--i': i } as CSSProperties}>
                <div className={styles.backendHead}>
                  <span className={styles.backendIcon} aria-hidden="true">
                    {a.id === 'sw' ? <Cpu size={18} strokeWidth={1.7} /> : <MonitorCog size={18} strokeWidth={1.7} />}
                  </span>
                  <Pill tone={lvl.tone} dot>
                    {lvl.label}
                  </Pill>
                </div>
                <h3 className={styles.api}>{a.api}</h3>
                <p className={styles.device}>{a.device}</p>

                {a.level === 'unsupported' ? (
                  <p className={styles.none}>{lvl.hint}</p>
                ) : (
                  <dl className={styles.codecs}>
                    {(
                      [
                        [td.decode, a.decode],
                        [td.encode, a.encode],
                      ] as const
                    ).map(([k, list]) => (
                      <div key={k}>
                        <dt>{k}</dt>
                        <dd>
                          {list.map((c) => (
                            <span key={c} className={styles.codec}>
                              {c}
                            </span>
                          ))}
                        </dd>
                      </div>
                    ))}
                  </dl>
                )}
                {a.note && <p className={styles.note}>{a.note}</p>}
              </li>
            )
          })}
        </ul>
      </section>

      <div className={styles.split}>
        <section className={styles.section}>
          <header className={styles.sectionHead}>
            <h2>{td.storage}</h2>
            <p>{td.storageHint}</p>
          </header>
          <ul className={styles.storage}>
            {health.storage.map((s, i) => {
              const cap = s.quotaGb ?? s.totalGb
              const Icon = i === 0 ? Film : i === 1 ? HardDrive : Database
              return (
                <li key={s.label} className={styles.store}>
                  <span className={styles.storeIcon} aria-hidden="true">
                    <Icon size={16} strokeWidth={1.8} />
                  </span>
                  <div className={styles.storeMain}>
                    <div className={styles.storeHead}>
                      <span>{s.label}</span>
                      <span className="tabular">
                        {formatNumber(s.usedGb, 3)} <span className={styles.of}>/ {cap} {gb}</span>
                      </span>
                    </div>
                    <Meter value={s.usedGb / cap} />
                    <span className={styles.storeHint}>{s.quotaGb ? td.quota : td.volume}</span>
                  </div>
                </li>
              )
            })}
          </ul>
        </section>

        <section className={styles.section}>
          <header className={styles.sectionHead}>
            <h2>{td.dependencies}</h2>
            <p>{issues === 0 ? td.allAnswer : td.toWatch(issues)}</p>
          </header>
          <ul className={styles.deps}>
            {health.dependencies.map((d) => {
              const Icon = depIcon[d.state]
              return (
                <li key={d.name} className={styles.dep} data-state={d.state}>
                  <span className={styles.depIcon} aria-hidden="true">
                    <Icon size={15} strokeWidth={2.2} />
                  </span>
                  <div className={styles.depMain}>
                    <span className={styles.depName}>{d.name}</span>
                    <span className={styles.depDetail}>{d.detail}</span>
                  </div>
                  <span className={styles.depState}>{td.depStates[d.state]}</span>
                </li>
              )
            })}
          </ul>
        </section>
      </div>
    </>
  )
}
