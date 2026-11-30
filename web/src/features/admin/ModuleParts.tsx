import { Check } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { errorText } from '../../api/errors'
import type { Module, ModuleSetting } from '../../lib/catalog'
import { capabilityRows } from './modulesMeta'
import styles from './ModuleParts.module.css'
import { Segmented } from './ui'
import { Switch } from '../../design/primitives/Switch'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'

/* Pieces shared by the module cards, panel and activation flow. */

export function Capabilities({ m }: { m: Pick<Module, 'capabilities'> }) {
  const rows = capabilityRows(m)
  if (rows.length === 0) return <p className={styles.muted}>{t.server.modules.capabilities.none}</p>
  return (
    <ul className={styles.caps}>
      {rows.map((r, i) => (
        <li key={i}>
          <span className={styles.capIcon} aria-hidden="true">
            <r.icon size={15} />
          </span>
          <span>
            <b>{r.text}</b>
            {r.why && <small>{r.why}</small>}
          </span>
        </li>
      ))}
    </ul>
  )
}

/* ---------- Settings: label above, control below ---------- */

type Saving = { state: 'idle' } | { state: 'saving' } | { state: 'saved' } | { state: 'failed'; text: string }

/** Saves a setting and says how it went: « Enregistré » for a moment, or why it was refused. */
function useSaving(onSave: (v: unknown) => Promise<unknown> | void) {
  const [st, setSt] = useState<Saving>({ state: 'idle' })
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  const save = (v: unknown) => {
    window.clearTimeout(timer.current)
    setSt({ state: 'saving' })
    Promise.resolve(onSave(v)).then(
      () => {
        setSt({ state: 'saved' })
        timer.current = window.setTimeout(() => setSt({ state: 'idle' }), 2400)
      },
      (e) => setSt({ state: 'failed', text: errorText(e, 'modules') }),
    )
  }
  return { st, save }
}

export function Field({ s, onSave: persist }: { s: ModuleSetting; onSave: (v: unknown) => Promise<unknown> | void }) {
  const { st, save: onSave } = useSaving(persist)
  const [secret, setSecret] = useState('')
  // Unique on the page: the same setting may show in a module's detail and its activation flow at once.
  const id = `set-${useId()}`
  const choices = s.choices ?? []
  const control = (() => {
    switch (s.type) {
      case 'bool':
        return <Switch id={id} checked={!!s.value} onChange={(on) => onSave(on)} hue="var(--hue)" />
      case 'int':
        return (
          <input
            id={id}
            key={String(s.value)}
            className={`${styles.input} ${styles.num} tabular`}
            type="number"
            min={s.min}
            max={s.max}
            defaultValue={Number(s.value ?? s.default ?? 0)}
            onBlur={(e) => {
              const n = Math.min(s.max ?? Infinity, Math.max(s.min ?? -Infinity, Math.round(Number(e.target.value))))
              if (Number.isFinite(n) && n !== s.value) onSave(n)
              else e.target.value = String(s.value)
            }}
          />
        )
      case 'text':
        return (
          <input
            id={id}
            key={String(s.value)}
            className={styles.input}
            defaultValue={String(s.value ?? '')}
            onBlur={(e) => e.target.value.trim() !== s.value && onSave(e.target.value.trim())}
          />
        )
      case 'choice':
        // A few choices read best as a switch; many (languages…) as a list.
        return choices.length <= 3 ? (
          <Segmented label={s.label} value={String(s.value ?? s.default)} onChange={onSave} options={choices.map((c) => ({ id: c.value, label: c.label }))} />
        ) : (
          <select id={id} className={styles.select} value={String(s.value ?? s.default ?? '')} onChange={(e) => onSave(e.target.value)}>
            {choices.map((c) => (
              <option key={c.value} value={c.value}>
                {c.label}
              </option>
            ))}
          </select>
        )
      case 'secret':
        return (
          <span className={styles.secret}>
            <input
              id={id}
              className={styles.input}
              type="password"
              autoComplete="off"
              value={secret}
              placeholder={s.has_value ? t.server.modules.secretSet : t.server.modules.secretUnset}
              onChange={(e) => setSecret(e.target.value)}
            />
            <Button
              variant="secondary" size="sm"
              disabled={!secret}
              onClick={() => {
                onSave(secret)
                setSecret('')
              }}
            >
              {t.common.save}
            </Button>
            {s.has_value && (
              <Button variant="secondary" size="sm" onClick={() => onSave(null)}>
                {t.common.remove}
              </Button>
            )}
          </span>
        )
    }
  })()
  const inline = s.type === 'bool' || s.type === 'int'
  return (
    <div className={styles.field} data-inline={inline || undefined}>
      <label htmlFor={id} className={styles.fieldText}>
        <b>
          {s.label}
          {s.type === 'secret' && s.has_value && <span className={styles.set}>{t.server.modules.set}</span>}
        </b>
        {s.help && <small>{s.help}</small>}
      </label>
      <div className={styles.control} aria-busy={st.state === 'saving' || undefined}>
        {control}
      </div>
      <span className={styles.saving} role="status">
        {st.state === 'saved' && (
          <span className={styles.saved}>
            <Check size={13} aria-hidden="true" /> {t.server.modules.saved}
          </span>
        )}
        {st.state === 'failed' && <span className={styles.failed}>{st.text}</span>}
      </span>
    </div>
  )
}
