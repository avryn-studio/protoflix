import { t } from '../../../i18n'
import { Capabilities, Field } from '../ModuleParts'
import parts from '../ModuleParts.module.css'
import type { ModuleSetting } from '../../../lib/catalog'
import type { Check, Manifest } from './api'
import styles from './Studio.module.css'

/*
 * The settings an administrator will fill: each with its key, its label, its help,
 * its type and what the type allows (a default, bounds, choices). Beside them,
 * what the administrator will see in the module's panel, drawn by the panel's own
 * components: the settings form and the list of what the module does.
 */

type Setting = NonNullable<Manifest['settings']>[number]

const settingTypes = ['text', 'int', 'bool', 'choice', 'secret'] as const

/** A setting without what its type does not have. */
function cleanSetting(s: Setting): Setting {
  const out = { ...s }
  if (out.type === 'secret' || out.default === '' || out.default === undefined) delete out.default
  if (out.type !== 'int') {
    delete out.min
    delete out.max
  }
  if (out.type !== 'choice') delete out.choices
  if (!out.help) delete out.help
  if (!out.required) delete out.required
  return out
}

/** Choices are written one per line, « value | label ». */
const choicesText = (c: Setting['choices']) => (c ?? []).map((x) => (x.label && x.label !== x.value ? `${x.value} | ${x.label}` : x.value)).join('\n')
const parseChoices = (s: string) =>
  s
    .split('\n')
    .map((l) => l.split('|').map((x) => x.trim()))
    .filter(([v]) => v)
    .map(([value, label]) => ({ value, label: label || value }))

export function SettingsDesigner({ manifest, onChange }: { manifest: Manifest; onChange: (m: Manifest) => void }) {
  const ts = t.server.studio.module
  const settings = manifest.settings ?? []
  const set = (list: Setting[]) => onChange({ ...manifest, settings: list })
  const edit = (i: number, s: Partial<Setting>) => set(settings.map((x, j) => (j === i ? cleanSetting({ ...x, ...s }) : x)))
  const move = (i: number, by: number) => {
    const j = i + by
    if (j < 0 || j >= settings.length) return
    const next = [...settings]
    ;[next[i], next[j]] = [next[j], next[i]]
    set(next)
  }
  return (
    <fieldset className={styles.group}>
      <legend>{ts.settings}</legend>
      {settings.map((s, i) => (
        <div key={i} className={styles.setting}>
          <div className={styles.settingHead}>
            <code>{s.key}</code>
            <button type="button" className={styles.linkButton} onClick={() => move(i, -1)} disabled={i === 0} aria-label={ts.up(s.key)}>
              ↑
            </button>
            <button type="button" className={styles.linkButton} onClick={() => move(i, 1)} disabled={i === settings.length - 1} aria-label={ts.down(s.key)}>
              ↓
            </button>
            <button type="button" className={styles.linkButton} onClick={() => set(settings.filter((_, j) => j !== i))}>
              {ts.remove}
            </button>
          </div>
          <div className={styles.grid2}>
            <label className={styles.field}>
              <span>{ts.key}</span>
              <input value={s.key} onChange={(e) => edit(i, { key: e.target.value })} spellCheck={false} />
            </label>
            <label className={styles.field}>
              <span>{ts.type}</span>
              <select value={s.type} onChange={(e) => edit(i, { type: e.target.value })}>
                {settingTypes.map((x) => (
                  <option key={x} value={x}>
                    {ts.types[x]}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <label className={styles.field}>
            <span>{ts.label}</span>
            <input value={s.label} maxLength={120} onChange={(e) => edit(i, { label: e.target.value })} />
          </label>
          <label className={styles.field}>
            <span>{ts.help}</span>
            <input value={s.help ?? ''} maxLength={500} onChange={(e) => edit(i, { help: e.target.value })} />
          </label>
          <label className={styles.check}>
            <input type="checkbox" checked={!!s.required} onChange={(e) => edit(i, { required: e.target.checked })} />
            <span>{ts.required}</span>
          </label>
          {s.type === 'int' && (
            <div className={styles.grid2}>
              <label className={styles.field}>
                <span>{ts.min}</span>
                <input type="number" value={s.min ?? ''} onChange={(e) => edit(i, { min: e.target.value === '' ? undefined : Number(e.target.value) })} />
              </label>
              <label className={styles.field}>
                <span>{ts.max}</span>
                <input type="number" value={s.max ?? ''} onChange={(e) => edit(i, { max: e.target.value === '' ? undefined : Number(e.target.value) })} />
              </label>
            </div>
          )}
          {s.type === 'choice' && (
            <label className={styles.field}>
              <span>{ts.choices}</span>
              <textarea rows={3} defaultValue={choicesText(s.choices)} onBlur={(e) => edit(i, { choices: parseChoices(e.target.value) })} spellCheck={false} />
            </label>
          )}
          {s.type !== 'secret' && (
            <label className={s.type === 'bool' ? styles.check : styles.field}>
              {s.type !== 'bool' && <span>{ts.default}</span>}
              {s.type === 'bool' ? (
                <input type="checkbox" checked={s.default === true} onChange={(e) => edit(i, { default: e.target.checked || undefined })} />
              ) : s.type === 'choice' ? (
                <select value={String(s.default ?? '')} onChange={(e) => edit(i, { default: e.target.value || undefined })}>
                  <option value="">{t.server.studio.inspector.none}</option>
                  {(s.choices ?? []).map((c) => (
                    <option key={c.value} value={c.value}>
                      {c.label}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  type={s.type === 'int' ? 'number' : 'text'}
                  value={String(s.default ?? '')}
                  onChange={(e) => edit(i, { default: e.target.value === '' ? undefined : s.type === 'int' ? Number(e.target.value) : e.target.value })}
                />
              )}
              {s.type === 'bool' && <span>{ts.defaultOn}</span>}
            </label>
          )}
          {s.type === 'secret' && <p className={styles.help}>{ts.secretHint}</p>}
        </div>
      ))}
      <button type="button" className={styles.linkButton} onClick={() => set([...settings, { key: `setting_${settings.length + 1}`, label: ts.newSetting, type: 'text' }])}>
        {ts.addSetting}
      </button>
    </fieldset>
  )
}

/** What the administrator will see in the module's panel, drawn by the panel itself. */
export function AdminView({ manifest, check }: { manifest: Manifest; check: Check | null }) {
  const ts = t.server.studio.module
  const caps = manifest.capabilities ?? {}
  const network = [
    ...(caps.network_hosts ?? []).map((h) => ({ host: h.host, why: h.why })),
    ...(caps.network_configured ? [{ host: t.server.studio.confirm.anyHost, why: caps.network_configured.why }] : []),
  ]
  const fields: ModuleSetting[] = (manifest.settings ?? []).map((s) => ({
    key: s.key,
    label: s.label,
    help: s.help,
    type: s.type as ModuleSetting['type'],
    value: s.default,
    default: s.default,
    min: s.min,
    max: s.max,
    choices: s.choices,
  }))
  return (
    <section className={styles.group} aria-label={ts.adminView}>
      <h3 className={styles.family}>{ts.adminView}</h3>
      <p className={styles.help}>{ts.adminViewHint}</p>
      <Capabilities m={{ capabilities: { network, storage: check?.analysis?.storage ? [ts.storage] : [] } }} />
      {fields.length > 0 && (
        <div className={parts.fields} inert>
          {fields.map((s) => (
            <Field key={s.key} s={s} onSave={() => undefined} />
          ))}
        </div>
      )}
    </section>
  )
}
