import { t } from '../../../i18n'
import type { Check, Manifest } from './api'
import { Images } from './Images'
import { AdminView, SettingsDesigner } from './SettingsDesigner'
import styles from './Studio.module.css'

/*
 * What the module says of itself: its name, its settings, its images, and the
 * capabilities its cards need (its screens are set in the Screens mode). These last are found from the graph, never typed:
 * the author only says why each host is contacted.
 */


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
          <label key={h.host} className={styles.field}>
            <span>{ts.why(h.host)}</span>
            <input value={h.why} maxLength={200}
              onChange={(e) => set('capabilities', { ...caps, network_hosts: caps.network_hosts!.map((x, j) => (j === i ? { ...x, why: e.target.value } : x)) })} />
          </label>
        ))}
        {caps.network_configured && (
          <label className={styles.field}>
            <span>{ts.whyConfigured(caps.network_configured.setting)}</span>
            <input value={caps.network_configured.why} maxLength={200}
              onChange={(e) => set('capabilities', { ...caps, network_configured: { ...caps.network_configured!, why: e.target.value } })} />
          </label>
        )}
        {caps.network_public && (
          <label className={styles.field}>
            <span>{ts.whyPublic}</span>
            <input value={caps.network_public.why} maxLength={200}
              onChange={(e) => set('capabilities', { ...caps, network_public: { ...caps.network_public!, why: e.target.value } })} />
          </label>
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
