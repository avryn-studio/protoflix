import { useState } from 'react'
import { Cpu, FileVideo, MonitorSmartphone, SlidersHorizontal, Stethoscope, Wifi } from 'lucide-react'
import type { components } from '../../api/schema'
import { planReason } from '../../api/errors'
import { formatBitrate, formatDuration, formatNumber } from '../../i18n'
import { api, ApiError } from '../../lib/api'
import { doctorText } from './text'
import styles from './DoctorPanel.module.css'

export type Diagnosis = components['schemas']['PlaybackDiagnosis']
type Finding = components['schemas']['PlaybackFinding']

const causeIcon = {
  network: Wifi,
  server: Cpu,
  client: MonitorSmartphone,
  file: FileVideo,
  settings: SlidersHorizontal,
}

/** A plan reason's parameters come back as text: numbers made numbers again. */
function params(p: Record<string, string> | undefined): Record<string, string | number> {
  const out: Record<string, string | number> = {}
  for (const [k, v] of Object.entries(p ?? {})) out[k] = /^-?\d+(\.\d+)?$/.test(v) ? Number(v) : v
  return out
}

/** What a finding says, in words. "who": the viewer's own device, or someone else's for the admin. */
function findingText(f: Finding, who: 'self' | 'device'): string {
  const d = doctorText()
  if (f.code.startsWith('plan.')) return planReason({ code: f.code.slice(5), params: params(f.params) } as never, who)
  switch (f.code) {
    case 'network_too_slow': {
      const got = Number(f.params?.throughput_bps ?? 0)
      const need = Number(f.params?.needed_bps ?? 0)
      return d.finding.network_too_slow(formatBitrate(got), need ? formatBitrate(need) : '')
    }
    case 'client_error':
      return d.finding.client_error(f.params?.error ?? '', f.params?.detail ?? '')
    case 'chain_busy':
      return d.finding.chain_busy(f.params?.chain ?? '', f.params?.reason ?? '')
    case 'server_too_slow':
    case 'device_struggles':
    case 'hardware_gave_way':
      return d.finding[f.code]
    default:
      return f.code
  }
}

/** The verdict and what was found: shared by the player and the administration. */
export function DiagnosisView({ dx, who }: { dx: Diagnosis; who: 'self' | 'device' }) {
  const d = doctorText()
  const m = dx.measures
  const verdict =
    dx.verdict === 'stalled' ? d.verdict.stalled(dx.stalls, formatDuration(dx.stall_ms)) : dx.verdict === 'smooth' ? d.verdict.smooth : d.verdict.unknown
  return (
    <div className={styles.view}>
      <p className={styles.verdict} data-verdict={dx.verdict}>
        {verdict}
      </p>
      {dx.findings.length === 0 && dx.verdict !== 'unknown' && <p className={styles.quiet}>{d.nothing}</p>}
      <ul className={styles.findings}>
        {dx.findings.map((f, i) => {
          const Icon = causeIcon[f.cause]
          const fix = f.fix ? (d.fix as Record<string, string>)[f.fix] : undefined
          return (
            <li key={`${f.code}-${i}`} className={styles.finding} data-severity={f.severity}>
              <Icon size={16} aria-hidden="true" className={styles.icon} />
              <div>
                <p className={styles.cause}>
                  {d.cause[f.cause]} · {d.severity[f.severity]}
                </p>
                <p>{findingText(f, who)}</p>
                {fix && <p className={styles.fix}>{fix}</p>}
              </div>
            </li>
          )
        })}
      </ul>
      {m.samples > 0 && (
        <dl className={styles.measures}>
          {m.throughput_min_bps != null && m.throughput_avg_bps != null && (
            <div>
              <dt>{d.measures.throughput}</dt>
              <dd>{d.measures.throughputValue(formatBitrate(m.throughput_min_bps), formatBitrate(m.throughput_avg_bps))}</dd>
            </div>
          )}
          {m.needed_bps != null && (
            <div>
              <dt>{d.measures.needed}</dt>
              <dd>{formatBitrate(m.needed_bps)}</dd>
            </div>
          )}
          {m.buffer_min_ms != null && (
            <div>
              <dt>{d.measures.buffer}</dt>
              <dd>{formatDuration(m.buffer_min_ms)}</dd>
            </div>
          )}
          {m.speed_min != null && m.speed_avg != null && (
            <div>
              <dt>{d.measures.speed}</dt>
              <dd>{d.measures.speedValue(formatNumber(m.speed_min, 2), formatNumber(m.speed_avg, 2))}</dd>
            </div>
          )}
        </dl>
      )}
    </div>
  )
}

/** "Why does it stutter?": asked on demand, for one session. */
export function DoctorPanel({ sessionId, who = 'self', admin = false }: { sessionId: string; who?: 'self' | 'device'; admin?: boolean }) {
  const d = doctorText()
  const [state, setState] = useState<{
    busy: boolean
    dx?: Diagnosis
    error?: string
  }>({ busy: false })
  const ask = () => {
    setState((s) => ({ ...s, busy: true, error: undefined }))
    api<Diagnosis>(`/api/v1/playback/sessions/${encodeURIComponent(sessionId)}/diagnosis`)
      .then((dx) => setState({ busy: false, dx }))
      .catch((e: unknown) =>
        setState({
          busy: false,
          error: e instanceof ApiError && e.code === 'module_disabled' ? d.off : d.failed,
        }),
      )
  }
  return (
    <section className={styles.panel} aria-label={d.title}>
      {state.dx && <DiagnosisView dx={state.dx} who={who} />}
      {state.error && <p className={styles.quiet}>{state.error}</p>}
      <button type="button" className={styles.ask} onClick={ask} disabled={state.busy}>
        <Stethoscope size={15} aria-hidden="true" />
        {state.busy ? d.reading : state.dx ? d.again : admin ? d.askAdmin : d.ask}
      </button>
    </section>
  )
}
