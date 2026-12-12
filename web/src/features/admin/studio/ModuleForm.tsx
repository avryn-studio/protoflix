import { t } from '../../../i18n'
import type { Check, Manifest } from './api'
import { Images } from './Images'
import { whyField } from './problems'
import { AdminView, SettingsDesigner } from './SettingsDesigner'
import styles from './Studio.module.css'

/*
 * What the module says of itself: its name, its settings, its images, and the
 * capabilities its cards need (its screens are set in the Screens mode). These last are found from the graph, never typed:
 * the author only says why each host is contacted.
 */


/** Why an address is contacted: required, and marked so while it is empty. */
function WhyField({ id, label, value, onChange }: { id: string; label: string; value: string; onChange: (v: string) => void }) {
  const ts = t.server.studio.module
  const empty = !value.trim()
  return (
    <label className={styles.field}>
      <span>{label} *</span>
      <input id={id} value={value} maxLength={200} required aria-invalid={empty || undefined} aria-describedby={empty ? `${id}-help` : undefined} placeholder={ts.whyExample} onChange={(e) => onChange(e.target.value)} />
      {empty && (
        <span id={`${id}-help`} className={styles.required}>
          {ts.whyRequired}
        </span>
      )}
    </label>
  )
}

export function ModuleForm({ draft, manifest, check, onChange, onAssets }: { draft: string; manifest: Manifest; check: Check | null; onChange: (m: Manifest) => void; onAssets: () => void }) {
  const ts = t.server.studio.module
  const set = (k: string, v: unknown) => onChange({ ...manifest, [k]: v })
  const caps = manifest.capabilities ?? {}
  const a = check?.analysis
  return (
    <div className={styles.moduleForm}>
      <fieldset className={styles.group}>
        <legend>{ts.identity}</legend>
        <label className={styles.field}>
          <span>{ts.id}</span>
          <input value={manifest.id} readOnly />
        </label>
        <label className={styles.field}>
          <span>{ts.name}</span>
          <input value={manifest.name} maxLength={80} onChange={(e) => set('name', e.target.value)} />
        </label>
        <label className={styles.field}>
          <span>{ts.description}</span>
          <textarea rows={3} maxLength={1000} value={String(manifest.description ?? '')} onChange={(e) => set('description', e.target.value)} />
        </label>
        <label className={styles.field}>
          <span>{ts.version}</span>
          <input value={String(manifest.version ?? '')} maxLength={32} onChange={(e) => set('version', e.target.value)} />
        </label>
      </fieldset>

      <SettingsDesigner manifest={manifest} onChange={onChange} />
      <Images draft={draft} onChange={onAssets} />

      <fieldset className={styles.group}>
        <legend>{ts.capabilities}</legend>
        <p className={styles.help}>{ts.capabilitiesHint}</p>
        {!caps.network_hosts?.length && !caps.network_configured && !caps.network_public && <p className={styles.help}>{ts.noNetwork}</p>}
        {caps.network_hosts?.map((h, i) => (
          <WhyField key={h.host} id={whyField(h.host)} label={ts.why(h.host)} value={h.why}
            onChange={(why) => set('capabilities', { ...caps, network_hosts: caps.network_hosts!.map((x, j) => (j === i ? { ...x, why } : x)) })} />
        ))}
        {caps.network_configured && (
          <WhyField id={whyField('configured')} label={ts.whyConfigured(caps.network_configured.setting)} value={caps.network_configured.why}
            onChange={(why) => set('capabilities', { ...caps, network_configured: { ...caps.network_configured!, why } })} />
        )}
        {caps.network_public && (
          <WhyField id={whyField('public')} label={ts.whyPublic} value={caps.network_public.why}
            onChange={(why) => set('capabilities', { ...caps, network_public: { ...caps.network_public!, why } })} />
        )}
        {a && (
          <ul className={styles.plain}>
            {!!a.secrets?.length && <li>{ts.secrets(a.secrets.join(', '))}</li>}
            {a.storage && <li>{ts.storage}</li>}
            {!!a.timer_min && <li>{ts.timer(a.timer_min)}</li>}
          </ul>
        )}
      </fieldset>
      <AdminView manifest={manifest} check={check} />
    </div>
  )
}
