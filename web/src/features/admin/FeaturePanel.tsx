import { AlertTriangle, Trash2 } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { Switch } from '../../design/primitives/Switch'
import { t } from '../../i18n'
import { Capabilities, Field } from './ModuleParts'
import parts from './ModuleParts.module.css'
import det from './ModuleDetail.module.css'
import styles from './FeaturePanel.module.css'
import { stateLabel } from './modulesMeta'
import type { FeatureChange, ServerFeature } from './serverFeatures'

/**
 * A function of the server, set where it is used (a metadata source, the
 * updates): its switch and state, what is missing, its settings, the hosts
 * it contacts once on (shown before the yes), and forgetting its settings.
 */
export function FeaturePanel({
  f,
  icon: Icon,
  hue,
  onChange,
  onPurge,
  locked,
  children,
}: {
  f: ServerFeature
  icon: LucideIcon
  hue: string
  onChange: (change: FeatureChange) => Promise<unknown>
  onPurge?: () => Promise<void>
  /** The switch cannot move (a server that cannot update itself). */
  locked?: boolean
  children?: ReactNode
}) {
  const tf = t.server.features
  const tm = t.server.modules
  const on = f.state !== 'disabled'
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [purge, setPurge] = useState(false)
  const [understood, setUnderstood] = useState(false)
  const fault = f.state_detail && (f.state === 'error' || f.state === 'needs_setup' || f.state === 'unavailable')
  const run = (fn: () => Promise<unknown>) => {
    setBusy(true)
    setError('')
    fn()
      .catch((e) => setError(errorText(e, 'modules')))
      .finally(() => setBusy(false))
  }

  return (
    <section className={styles.panel} style={{ '--hue': hue } as CSSProperties} aria-labelledby={`feature-${f.id}`}>
      <header className={styles.head}>
        <span className={parts.mark} data-off={!on || undefined} aria-hidden="true">
          <Icon size={18} strokeWidth={1.8} />
        </span>
        <div className={styles.title}>
          <h3 id={`feature-${f.id}`}>{f.name}</h3>
          <span className={parts.state} data-state={f.state}>
            <span className={parts.stateDot} aria-hidden="true" />
            {stateLabel(f.state)}
          </span>
        </div>
        <Switch label={on ? tm.disableName(f.name) : tm.enableName(f.name)} checked={on} disabled={busy || locked} onChange={(v) => run(() => onChange({ enabled: v }))} hue="var(--hue)" />
      </header>
      <p className={styles.desc}>{f.description}</p>
      {fault && (
        <p className={parts.callout} data-state={f.state}>
          <AlertTriangle size={16} aria-hidden="true" />
          <span>{f.state_detail}</span>
        </p>
      )}
      {error && (
        <p className={parts.error} role="alert">
          {error}
        </p>
      )}
      {children}
      {f.settings.length > 0 && (
        <div className={parts.fields}>
          {f.settings.map((s) => (
            <Field key={s.key} s={s} onSave={(v) => onChange({ settings: { [s.key]: v } })} />
          ))}
        </div>
      )}
      {/* Before the yes the hosts are in view; once on, a click away. */}
      <details className={styles.more} open={!on || undefined} key={String(on)}>
        <summary>{tf.contacts}</summary>
        <Capabilities m={f} />
      </details>
      {onPurge && (
        <footer className={styles.foot}>
          {purge ? (
            <div className={det.purge} role="group" aria-label={tf.forgetGroup(f.name)}>
              <p>{tf.forgetText(f.name)}</p>
              <label className={parts.check}>
                <input type="checkbox" checked={understood} onChange={(e) => setUnderstood(e.target.checked)} />
                {tm.understood}
              </label>
              <div className={det.purgeActions}>
                <Button variant="danger" size="sm" disabled={!understood} busy={busy} onClick={() => run(() => onPurge().then(() => setPurge(false)))}>
                  {tf.forgetConfirm}
                </Button>
                <Button variant="ghost" size="sm" onClick={() => setPurge(false)}>
                  {t.common.cancel}
                </Button>
              </div>
            </div>
          ) : (
            <Button variant="ghost" size="sm" icon={<Trash2 size={14} />} disabled={on} title={on ? tf.forgetOffFirst : undefined} onClick={() => setPurge(true)} className={det.eraseBtn}>
              {tf.forget}
            </Button>
          )}
        </footer>
      )}
    </section>
  )
}
