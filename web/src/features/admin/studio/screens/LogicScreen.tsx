import { Workflow } from 'lucide-react'
import { useState } from 'react'
import { t } from '../../../../i18n'
import { Button } from '../../../../design/primitives/Button'
import type { Manifest } from '../api'
import type { Graph } from '../model'
import { Rendered } from '../Rendered'
import { problemOf, useScreenActions, useTrial } from '../trial'
import type { Shown } from '../trial'
import styles from './Designer.module.css'

/*
 * A screen made in the logic, shown in the designer as it is: a trial draws it
 * with the settings of the trials. It is read here, not changed; « Le reprendre
 * ici » turns its block cards into widgets, « Voir sa logique » leads to them.
 */

type Props = {
  draft: string
  manifest: Manifest
  graph: Graph
  settings: Record<string, unknown>
  surface: string
  client: 'web' | 'tv'
  lang: string
  onLogic: () => void
  onTakeOver: () => void
  onTry: () => void
}

export function LogicScreen(p: Props) {
  const tw = t.server.studio.designer
  const [params, setParams] = useState<Record<string, string>>({})
  const defaults = Object.fromEntries((p.manifest.settings ?? []).filter((s) => s.default !== undefined).map((s) => [s.key, s.default]))
  const settings = { ...defaults, ...p.settings }
  const missing = (p.manifest.settings ?? []).filter((s) => s.required && s.type !== 'bool' && String(settings[s.key] ?? '').trim() === '')
  const doc = { draft: p.draft, manifest: p.manifest, graph: p.graph, settings }
  const trial = useTrial(
    doc,
    missing.length ? null : { draft: p.draft, event: 'surface_render', surface: p.surface, params, locale: p.lang, audience: 'admin' },
    true,
    500,
  )
  const actions = useScreenActions(doc, { surface: p.surface, params, locale: p.lang, audience: 'admin' }, (_s, prm) => setParams(prm), trial.run)
  const problem = trial.error || problemOf(trial.res)
  const page = trial.res && !problem ? (trial.res.preview as Shown) : null
  return (
    <div className={styles.logicScreen}>
      <div className={styles.logicBanner}>
        <Workflow size={18} aria-hidden="true" />
        <div className={styles.logicText}>
          <strong>{tw.inLogic}</strong>
          <span>{tw.inLogicNow}</span>
        </div>
        <Button variant="secondary" size="sm" onClick={p.onLogic}>
          {tw.seeLogic}
        </Button>
        <Button variant="contrast" size="sm" onClick={p.onTakeOver} title={tw.takeOverHelp}>
          {tw.takeOver}
        </Button>
      </div>
      {missing.length ? (
        <div className={styles.logicNeeds}>
          <p>{tw.needsSettings(missing.map((m) => m.label || m.key).join(', '))}</p>
          <Button variant="secondary" size="sm" onClick={p.onTry}>
            {tw.openTrial}
          </Button>
        </div>
      ) : problem ? (
        <p className={styles.logicProblem} role="alert">
          {problem}
        </p>
      ) : page ? (
        <Rendered page={page} client={p.client} actions={actions} params={params} setParams={setParams} reading={trial.busy} />
      ) : (
        <p className={styles.help}>{tw.drawing}</p>
      )}
    </div>
  )
}
