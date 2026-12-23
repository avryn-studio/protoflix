import { Check, ChevronDown, Gauge } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { errorText } from '../../api/errors'
import {
  transcodePlacementResource,
  transcodePolicyApi,
  transcodePolicyResource,
  transcodeSettingsResource,
  type TranscodeEstimate,
  type TranscodePolicyView,
} from '../../api/resources/admin'
import { invalidate, put, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Select } from '../../design/primitives/Field'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { formatDate, formatList, t } from '../../i18n'
import { Row } from './server/parts'
import styles from './server/parts.module.css'
import own from './PowerModes.module.css'

/**
 * The power mode of the conversions (ADR 0062): the three modes side by side,
 * each with what it gives and costs on this machine, then every detail, whose
 * change makes the mode custom. `children`: the detail's older settings, `after`: the cards one by one.
 */
export function PowerModes({ children, after }: { children?: ReactNode; after?: ReactNode }) {
  const view = useResource(transcodePolicyResource)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const tp = t.server.power
  const v = view.data
  // While the bench measures, its state and then its figures come in.
  const running = !!v?.bench_running
  useEffect(() => {
    if (!running) return
    const timer = setInterval(() => invalidate(transcodePolicyResource), 10_000)
    return () => clearInterval(timer)
  }, [running])
  // An older server, or one without conversions: the older settings alone.
  if (!v)
    return (
      <>
        <div className={styles.rows}>{children}</div>
        {after}
      </>
    )
  const s = v.settings
  const custom = s.mode === 'custom'

  const save = async (body: TranscodePolicyView['settings'], done: string) => {
    setBusy(true)
    setError('')
    try {
      put(transcodePolicyResource, [], await transcodePolicyApi.save(body))
      invalidate(transcodeSettingsResource)
      invalidate(transcodePlacementResource)
      toast(done)
    } catch (e) {
      setError(errorText(e, 'general'))
    } finally {
      setBusy(false)
    }
  }

  const remeasure = async () => {
    setBusy(true)
    setError('')
    try {
      await transcodePolicyApi.bench()
      toast(tp.benchQueued)
      invalidate(transcodePolicyResource)
    } catch (e) {
      setError(errorText(e, 'general'))
    } finally {
      setBusy(false)
    }
  }
  const benchState = running ? tp.benchRunning : v.bench_due ? tp.benchDue : null
  const over = v.estimate.over_measured ?? []
  const noGain = v.estimate.sharing_no_gain ?? []
  const nameOf = (n: string) => v.chains.find((c) => c.name === n)?.label ?? n

  return (
    <section className={styles.section} aria-labelledby="power-mode">
      <header className={styles.sectionHead}>
        <h2 id="power-mode">{tp.title}</h2>
        <p>{tp.hint}</p>
      </header>

      <div className={own.modes} role="radiogroup" aria-label={tp.label}>
        {v.modes.map((m) => {
          const on = s.mode === m.mode
          return (
            <button
              key={m.mode}
              type="button"
              role="radio"
              aria-checked={on}
              className={own.mode}
              data-on={on || undefined}
              disabled={busy}
              onClick={() => !on && save({ mode: m.mode }, tp.saved(tp.modes[m.mode]?.name ?? m.mode))}
            >
              <span className={own.modeHead}>
                <b>{tp.modes[m.mode]?.name ?? m.mode}</b>
                {on && (
                  <span className={own.chosen}>
                    <Check size={14} strokeWidth={2.6} aria-hidden="true" />
                    {tp.current}
                  </span>
                )}
              </span>
              <span className={own.modeText}>{tp.modes[m.mode]?.text}</span>
              <Figures e={m.estimate} />
              {(m.settings.budget_percent ?? 100) < 100 && <span className={own.source}>{tp.budgetOf(m.settings.budget_percent ?? 100)}</span>}
              <span className={own.source}>{m.estimate.measured && v.bench_at ? tp.measuredOn(formatDate(v.bench_at)) : tp.estimatedTag}</span>
            </button>
          )
        })}
      </div>

      {custom && (
        <div className={own.custom} role="status">
          <span className={own.modeHead}>
            <b>{tp.custom}</b>
            <span className={own.chosen}>
              <Check size={14} strokeWidth={2.6} aria-hidden="true" />
              {tp.current}
            </span>
          </span>
          <span className={own.modeText}>{tp.customText}</span>
          <Figures e={v.estimate} />
          {over.length > 0 && <span className={own.limit}>{tp.overMeasured(formatList(over.map(nameOf)))}</span>}
          {noGain.length > 0 && <span className={own.limit}>{tp.sharingNoGain(formatList(noGain.map(nameOf)))}</span>}
        </div>
      )}

      <div className={own.bench}>
        <p className={own.note} role="status">
          {v.bench_at ? tp.measured(formatDate(v.bench_at)) : tp.estimated}
          {benchState && ` ${benchState}`}
        </p>
        <Button variant="secondary" size="sm" icon={<Gauge />} busy={busy && !running} disabled={busy || running} onClick={remeasure}>
          {running ? tp.benchButtonRunning : tp.benchButton}
        </Button>
      </div>
      {error && (
        <p className={styles.wait} role="alert">
          {error}
        </p>
      )}

      <details className={own.detail}>
        <summary>
          <ChevronDown size={17} aria-hidden="true" />
          {tp.detail}
        </summary>
        <p className={own.note}>{tp.detailHint}</p>
        <div className={styles.rows}>
        <Row title={tp.release} hint={tp.releaseText} asLabel>
          <Switch
            checked={!!s.release}
            disabled={busy}
            onChange={(on) => save({ ...s, mode: 'custom', release: on, release_ahead_minutes: s.release_ahead_minutes || 10 }, tp.releaseSaved(on))}
          />
        </Row>
        <Row title={tp.budget} hint={tp.budgetText} asLabel>
          <Select
            value={s.budget_percent ?? 100}
            disabled={busy}
            onChange={(e) => {
              const n = Number(e.target.value)
              save({ ...s, mode: 'custom', budget_percent: n, release_ahead_minutes: s.release_ahead_minutes || 10 }, tp.budgetSaved(n))
            }}
          >
            {[100, 90, 80, 70, 60, 50].map((n) => (
              <option key={n} value={n}>
                {n} %
              </option>
            ))}
          </Select>
        </Row>
        {children}
        </div>
        {after}
      </details>
    </section>
  )
}

/** Playbacks at once: a range, heavy remux to typical film, where the bench
 * measured each chain's cost film by film. */
function viewers(heavy: number, typical: number | undefined, one: (n: number) => string, range: (lo: number, hi: number) => string) {
  return typical !== undefined && typical > heavy ? range(heavy, typical) : one(heavy)
}

/** What a mode gives and costs, in words. */
function Figures({ e }: { e: TranscodeEstimate }) {
  const tp = t.server.power
  const limits = (e.limits ?? []).map((l) => tp.limits[l] ?? l)
  return (
    <ul className={own.figures}>
      <li>{viewers(e.viewers_4k, e.viewers_4k_typical, tp.viewers4k, tp.viewers4kRange)}</li>
      <li>{viewers(e.viewers_1080, e.viewers_1080_typical, tp.viewers1080, tp.viewers1080Range)}</li>
      <li>{tp.watts(e.watts_idle, e.watts_busy)}</li>
      <li>{tp.cpu(e.cpu_share)}</li>
      {limits.length > 0 && <li className={own.limit}>{tp.limitedBy(formatList(limits))}</li>}
    </ul>
  )
}
