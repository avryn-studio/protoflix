import { ArrowRight, Check, X } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import type { Catalog, Module } from '../../lib/catalog'
import { Dialog } from '../../design/primitives/Dialog'
import { Capabilities, Field } from './ModuleParts'
import { ModuleSetup } from './ModuleSetup'
import styles from './ModuleFlow.module.css'
import { elsewhereOf, genericSettings, lookOf, nextOf, setupOf } from './modulesMeta'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { t } from '../../i18n'
import { toast } from '../../design/primitives/toast'

export type FlowStart = 'enable' | 'setup' | 'settings' | 'disable'
type Step = 'enable' | 'setup' | 'settings' | 'done' | 'disable'

/**
 * Switching a module on, as one guided flow: what it will do, then what it
 * needs (an account, a box, its settings), then where to use it. Switching
 * off names the modules that go with it.
 */
export function ModuleFlow({ id, start, catalog, onClose }: { id: string; start: FlowStart; catalog: Catalog; onClose: () => void }) {
  const m = catalog.modules.find((x) => x.id === id)
  const [step, setStep] = useState<Step>(start)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  if (!m) return null

  const byId = (x: string) => catalog.modules.find((y) => y.id === x)
  const deps = m.requires.map(byId).filter((x): x is Module => !!x && x.state === 'disabled')
  const dependents = (m.required_by ?? []).map(byId).filter((x): x is Module => !!x && x.state !== 'disabled')
  const setup = setupOf(m.id)
  const fields = genericSettings(m)
  // A required setting still empty (an API key…): the module says so.
  const missing = m.state === 'needs_setup' && !setup
  const elsewhere = elsewhereOf(m)
  const after: Step = setup ? 'setup' : fields.length ? 'settings' : 'done'
  const { icon: Icon, hue } = lookOf(m)

  const run = async (fn: () => Promise<void>, next: Step | null) => {
    setBusy(true)
    setError('')
    try {
      await fn()
      if (next) setStep(next)
      else onClose()
    } catch (e) {
      setError(errorText(e, 'modules'))
    } finally {
      setBusy(false)
    }
  }
  const enable = () =>
    run(async () => {
      for (const d of deps) await catalog.enable(d.id, true)
      await catalog.enable(m.id, true)
    }, after)
  const disable = () =>
    run(async () => {
      for (const d of dependents) await catalog.enable(d.id, false)
      await catalog.enable(m.id, false)
      const td = t.server.modules.done
      toast(dependents.length ? td.offMany(m.name, dependents.length) : td.off(m.name))
    }, null)

  const tf = t.server.modules.flow
  // The steps shown at the top: only for switching on.
  const path: { id: Step; label: string }[] =
    step === 'disable'
      ? []
      : [
          { id: 'enable', label: tf.enable },
          ...(setup ? [{ id: 'setup' as Step, label: setup.step }] : fields.length ? [{ id: 'settings' as Step, label: t.common.settings }] : []),
          { id: 'done', label: tf.ready },
        ]
  const at = path.findIndex((p) => p.id === step)
  const next = nextOf(m.id)

  return (
    <Dialog label={step === 'disable' ? t.server.modules.disableName(m.name) : t.server.modules.enableName(m.name)} onClose={onClose}>
      <div className={styles.flow} style={{ '--hue': hue } as CSSProperties}>
        <span className={styles.glow} aria-hidden="true" />
        <button className={styles.close} onClick={onClose} aria-label={t.common.close}>
          <X size={18} />
        </button>

        <header className={styles.head}>
          <span className={styles.mark} data-done={step === 'done' || undefined} aria-hidden="true">
            {step === 'done' ? <Check size={30} strokeWidth={2.6} /> : <Icon size={30} strokeWidth={1.7} />}
          </span>
          {path.length > 0 && (
            <ol className={styles.path} aria-label={tf.steps}>
              {path.map((p, i) => (
                <li key={p.id} data-state={i < at ? 'past' : i === at ? 'now' : 'next'} aria-current={i === at ? 'step' : undefined}>
                  <span className={styles.pathDot} aria-hidden="true">
                    {i < at ? <Check size={11} strokeWidth={3.4} /> : i + 1}
                  </span>
                  {p.label}
                </li>
              ))}
            </ol>
          )}
        </header>

        <div className={styles.body} key={step}>
          {step === 'enable' && (
            <>
              <h2 className={styles.title}>{t.server.modules.enableName(m.name)}</h2>
              <p className={styles.lead}>{m.description}</p>
              <h3 className={styles.h3}>{t.server.modules.whatItDoes}</h3>
              <Capabilities m={m} />
              {deps.length > 0 && (
                <p className={styles.note}>
                  {tf.needsBefore}
                  <b>{deps.map((d) => d.name).join(', ')}</b>
                  {tf.needsAfter}
                </p>
              )}
            </>
          )}

          {step === 'setup' && setup && (
            <>
              <h2 className={styles.title}>{setup.title}</h2>
              <p className={styles.lead}>{setup.lead}</p>
              <ModuleSetup
                m={m}
                source={catalog.source}
                focus
                onSet={(s) => catalog.update(m.id, s)}
                onReady={() => {
                  catalog.reload()
                  setStep('done')
                }}
              />
            </>
          )}

          {step === 'settings' && (
            <>
              <h2 className={styles.title}>{missing ? tf.missing : tf.adjust}</h2>
              <p className={styles.lead}>
                {missing ? m.state_detail : tf.defaults}
              </p>
              <div className={styles.fields}>
                {fields.map((s) => (
                  <Field key={s.key} s={s} onSave={(v) => catalog.update(m.id, { [s.key]: v })} />
                ))}
              </div>
            </>
          )}

          {step === 'done' && (
            <>
              <h2 className={styles.title}>{tf.isReady(m.name)}</h2>
              <p className={styles.lead}>{next?.text ?? tf.readyHint}</p>
            </>
          )}

          {step === 'disable' && (
            <>
              <h2 className={styles.title}>{tf.disableAsk(m.name)}</h2>
              {dependents.length > 0 && (
                <p className={styles.lead}>
                  <b>{dependents.map((d) => d.name).join(', ')}</b>
                  {tf.dependOn(dependents.length, m.name)}
                </p>
              )}
              <p className={styles.note}>{tf.keptOnOff}</p>
            </>
          )}

          {error && (
            <p className={styles.error} role="alert">
              {error}
            </p>
          )}
        </div>

        <footer className={styles.foot}>
          {step === 'enable' && (
            <>
              <Button variant="secondary" size="md" onClick={onClose}>
                {t.common.cancel}
              </Button>
              <Button variant="contrast" size="md" onClick={enable} disabled={busy} autoFocus>
                {busy ? tf.enabling : deps.length ? tf.enableAll(deps.length + 1) : tf.enable} <ArrowRight size={16} aria-hidden="true" />
              </Button>
            </>
          )}
          {step === 'setup' && (
            <>
              <span className={styles.later}>{tf.laterHint}</span>
              <Button variant="secondary" size="md" onClick={onClose}>
                {tf.later}
              </Button>
            </>
          )}
          {step === 'settings' && (
            <>
              {missing && (
                <Button variant="secondary" size="md" onClick={onClose}>
                  {tf.later}
                </Button>
              )}
              {elsewhere ? (
                <Link to={elsewhere.to} className={buttonClass('contrast', 'md')} viewTransition>
                  {elsewhere.label} <ArrowRight size={16} aria-hidden="true" />
                </Link>
              ) : (
                <Button variant="contrast" size="md" onClick={() => setStep('done')} disabled={missing}>
                  {t.common.continue} <ArrowRight size={16} aria-hidden="true" />
                </Button>
              )}
            </>
          )}
          {step === 'done' && (
            <>
              <Button variant="secondary" size="md" onClick={onClose}>
                {t.common.close}
              </Button>
              {next?.to && (
                <Link to={next.to} className={buttonClass('contrast', 'md')} viewTransition>
                  {next.label} <ArrowRight size={16} aria-hidden="true" />
                </Link>
              )}
            </>
          )}
          {step === 'disable' && (
            <>
              <Button variant="secondary" size="md" onClick={onClose}>
                {t.common.cancel}
              </Button>
              <Button variant="danger" size="md" onClick={disable} disabled={busy} autoFocus>
                {busy ? tf.disabling : dependents.length ? tf.disableAll(dependents.length + 1) : tf.disable}
              </Button>
            </>
          )}
        </footer>
      </div>
    </Dialog>
  )
}
