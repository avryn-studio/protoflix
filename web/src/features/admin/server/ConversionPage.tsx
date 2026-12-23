import { Cpu, Database, MonitorCog, Workflow } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { errorText } from '../../../api/errors'
import { optional, serverReportResource, transcodeApi, transcodeSettingsResource } from '../../../api/resources/admin'
import { useResource } from '../../../api/store'
import { Switch } from '../../../design/primitives/Switch'
import { toast } from '../../../design/primitives/toast'
import { t } from '../../../i18n'
import { hardwareOf } from '../format'
import { PowerModes } from '../PowerModes'
import { ReleaseAheadSetting } from '../ReleaseAheadSetting'
import type { Tone } from '../status'
import { TranscodeChains } from '../TranscodeChains'
import { refreshTranscoding } from '../transcodeRefresh'
import { PageHeader, Pill } from '../ui'
import own from './ConversionPage.module.css'
import { Group, Row } from './parts'
import styles from './parts.module.css'
import type { Report } from './report'

/** Gestion › Serveur › Conversion vidéo: how much of the machine it takes, then what does it. */
export function ConversionPage() {
  const probe = optional(useResource(serverReportResource)) as ReturnType<typeof optional<Report>>
  const ts = t.server.area.sections.conversion
  const tl = t.server.machine.live
  return (
    <>
      <PageHeader title={ts.title} description={ts.lead} />
      {probe.state === 'loading' && <p className={styles.wait}>{tl.reading}</p>}
      {probe.state === 'missing' && <p className={styles.wait}>{tl.missing}</p>}
      {probe.state === 'failed' && <p className={styles.wait}>{tl.failed}</p>}
      {probe.state === 'ok' && <Engine r={probe.data} />}
      {/* The power mode first (ADR 0062); every detail under it, whose change makes it custom. */}
      <PowerModes after={<TranscodeChains />}>
        <HybridSetting />
        <ReleaseAheadSetting />
      </PowerModes>
    </>
  )
}

/* ---------- What converts, as the server tried it ---------- */

function Part({ icon: Icon, title, value, full, state, tone, children }: { icon: LucideIcon; title: string; value: string; full?: string; state?: string; tone?: Tone; children: ReactNode }) {
  return (
    <li className={own.part}>
      <span className={own.icon} aria-hidden="true">
        <Icon size={19} strokeWidth={1.7} />
      </span>
      <div className={own.what}>
        <h3>{title}</h3>
        <p className={own.value} title={full}>
          {value}
        </p>
        <p className={own.text}>{children}</p>
      </div>
      {state && tone && (
        <Pill tone={tone} dot>
          {state}
        </Pill>
      )}
    </li>
  )
}

function Engine({ r }: { r: Report }) {
  const tm = t.server.machine
  const tl = tm.live
  const hw = hardwareOf(r.encoding.hardware)
  const sw = r.encoding.software
  const engine = r.engine.state
  return (
    <Group title={t.server.area.engineTitle} hint={tl.playbackHint}>
      <ul className={own.parts}>
        <Part
          icon={Workflow}
          title={tm.mediaEngine}
          value={engine === 'ok' ? `${r.engine.name} ${(r.engine.version ?? '').split('-')[0]}` : r.engine.name}
          full={r.engine.version}
          state={engine === 'ok' ? tl.engineOk : engine === 'missing' ? tl.engineMissing : tl.engineBroken}
          tone={engine === 'ok' ? 'success' : engine === 'missing' ? 'warning' : 'danger'}
        >
          {engine === 'ok' ? tl.engineOkText : engine === 'missing' ? tl.engineMissingText : tl.engineBrokenText(r.engine.path ?? 'FFmpeg')}
        </Part>
        {hw ? (
          <Part icon={Cpu} title={tl.videoConversion} value={tl.hardware(hw.name)} full={r.encoding.hardware} state={tl.active} tone="success">
            {tl.hardwareText(hw.what)}
            {sw === 'available' && tl.softwareFallback}
          </Part>
        ) : (
          <Part
            icon={Cpu}
            title={tl.videoConversion}
            value={tl.software}
            state={sw === 'available' ? tl.available : sw === 'no_engine' ? tl.noEngine : tl.unavailable}
            tone={sw === 'available' ? 'success' : sw === 'no_engine' ? 'warning' : 'danger'}
          >
            {sw === 'available' ? tl.softwareOk : sw === 'no_engine' ? tl.softwareNoEngine : tl.softwareFailed}
          </Part>
        )}
        {/* With a hardware chain, the line above names it already: this one is for the other case. */}
        {!hw && (
          <Part icon={MonitorCog} title={tm.demo.accel} value={r.accel.length ? tl.accelCount(r.accel.length) : tl.noAccel}>
            {tl.noAccelText}
          </Part>
        )}
        <Part
          icon={Database}
          title={tm.database}
          value={`${r.database.name} ${r.database.version ?? ''}`}
          state={r.database.state === 'ok' ? tl.dbOk : tl.dbDown}
          tone={r.database.state === 'ok' ? 'success' : 'danger'}
        >
          {tl.dbText}
        </Part>
      </ul>
    </Group>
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
    <Row title={tl.hybridTitle} hint={tl.hybridText} asLabel>
      <Switch checked={set.hybrid_decode} disabled={busy} onChange={change} />
    </Row>
  )
}
