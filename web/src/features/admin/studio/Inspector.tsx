import { useState } from 'react'
import { Trash2, Unlink } from 'lucide-react'
import { t } from '../../../i18n'
import { Switch } from '../../../design/primitives/Switch'
import { familyIcon, familyOf, hueOf } from './families'
import type { CardDoc } from './families'
import { roleOf } from './layout'
import { label, pinOf } from './model'
import type { Card, ConfigField, GraphNode, NodeInfo, Scope } from './model'
import { pinLabel, typeKind, typeLabel } from './pins'
import type { Why } from './explain'
import styles from './Studio.module.css'
import own from './Inspector.module.css'

/*
 * The card chosen on the canvas: its settings, the values of its inputs that
 * nothing is linked to, its links, and what the server says is wrong with it.
 */

type Props = {
  node: GraphNode
  info: NodeInfo | undefined
  card: Card | undefined
  scope: Scope
  locale: string
  onChange: (change: (n: GraphNode) => GraphNode) => void
  onRemove: () => void
  onUnlink: (to: string) => void
  /** The draft's images, for « Image du module ». */
  assets: string[]
  doc?: CardDoc
  /** A card's title, to say where a link comes from. */
  titleOf: (id: string) => string
  stop: boolean
  onStop: (on: boolean) => void
  /** What is wrong with the card, said for its author. */
  why?: Why
  /** What a setting may name: the module's screens, settings, variables, functions and actions. */
  refs?: Refs
}

/** The things of the module a card's setting names, each with its words. */
export type Refs = {
  surfaces: Choice[]
  settings: Choice[]
  variables: Choice[]
  functions: Choice[]
  actions: string[]
}
type Choice = { value: string; label: string }

/** The list a setting chooses from, if it names a thing of the module; « suggest » when a new name may be written. */
function choicesFor(card: string, field: string, refs?: Refs): { list: Choice[]; suggest?: boolean } | null {
  if (!refs) return null
  if (field === 'surface') return { list: refs.surfaces }
  // i18n-ignore: card kinds and setting names
  if (field === 'key' && card.startsWith('settings.')) return { list: refs.settings }
  // i18n-ignore: card kinds and setting names
  if (field === 'name' && card.startsWith('var.')) return { list: refs.variables }
  // i18n-ignore: a card kind and a setting name
  if (field === 'function' && card === 'function.call') return { list: refs.functions }
  if (field === 'action') return { list: refs.actions.map((a) => ({ value: a, label: a })), suggest: true }
  return null
}

/** A text that may be written per language: one field per language. */
function I18nInput({ value, onChange, labelText }: { value: unknown; onChange: (v: unknown) => void; labelText: string }) {
  const ts = t.server.studio
  const perLanguage = !!value && typeof value === 'object'
  const texts = perLanguage ? (value as Record<string, string>) : { fr: typeof value === 'string' ? value : '' }
  return (
    <div className={styles.i18n}>
      {perLanguage ? (
        Object.keys({ fr: '', en: '', ...texts }).map((lang) => (
          <label key={lang} className={styles.field}>
            <span>{ts.inspector.language(labelText, lang)}</span>
            <input value={texts[lang] ?? ''} onChange={(e) => onChange({ ...texts, [lang]: e.target.value })} />
          </label>
        ))
      ) : (
        <label className={styles.field}>
          <span>{labelText}</span>
          <input value={texts.fr} onChange={(e) => onChange(e.target.value)} />
        </label>
      )}
      <button type="button" className={styles.linkButton} onClick={() => onChange(perLanguage ? texts.fr ?? '' : { fr: texts.fr, en: '' })}>
        {perLanguage ? ts.inspector.oneLanguage : ts.inspector.perLanguage}
      </button>
    </div>
  )
}

function ConfigInput({
  field,
  value,
  onChange,
  assets,
  choices,
}: {
  field: ConfigField
  value: unknown
  onChange: (v: unknown) => void
  assets: string[]
  choices?: { list: Choice[]; suggest?: boolean } | null
}) {
  const ts = t.server.studio
  const name = (ts.configNames[field.name] ?? field.name) + (field.required ? ' *' : '')
  // A thing of the module: chosen in a list by its name, never typed from memory.
  if (choices && !choices.suggest) {
    const v = typeof value === 'string' ? value : ''
    const list = v && !choices.list.some((c) => c.value === v) ? [{ value: v, label: ts.inspector.missingRef(v) }, ...choices.list] : choices.list
    return (
      <label className={styles.field}>
        <span>{name}</span>
        <select value={v} onChange={(e) => onChange(e.target.value || undefined)}>
          <option value="" disabled={field.required}>
            {list.length ? ts.inspector.choose : ts.inspector.nothingToChoose}
          </option>
          {list.map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </select>
      </label>
    )
  }
  if (choices?.suggest) {
    const id = `suggest-${field.name}`
    return (
      <label className={styles.field}>
        <span>{name}</span>
        <input list={id} value={typeof value === 'string' ? value : ''} onChange={(e) => onChange(e.target.value === '' ? undefined : e.target.value)} spellCheck={false} />
        <datalist id={id}>
          {choices.list.map((c) => (
            <option key={c.value} value={c.value} />
          ))}
        </datalist>
      </label>
    )
  }
  switch (field.kind) {
    case 'asset': {
      const names = typeof value === 'string' && value && !assets.includes(value) ? [value, ...assets] : assets
      return (
        <label className={styles.field}>
          <span>{name}</span>
          <select value={typeof value === 'string' ? value : ''} onChange={(e) => onChange(e.target.value || undefined)}>
            <option value="">{assets.length ? ts.inspector.none : ts.inspector.noImage}</option>
            {names.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </label>
      )
    }
    case 'enum':
      return (
        <label className={styles.field}>
          <span>{name}</span>
          <select value={typeof value === 'string' ? value : ''} onChange={(e) => onChange(e.target.value || undefined)}>
            {!field.required && <option value="">{ts.inspector.none}</option>}
            {field.enum?.map((o) => (
              <option key={o} value={o}>
                {o}
              </option>
            ))}
          </select>
        </label>
      )
    case 'int':
      return (
        <label className={styles.field}>
          <span>{name}</span>
          <input type="number" min={field.min} max={field.max} value={typeof value === 'number' ? value : ''}
            onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))} />
        </label>
      )
    case 'bool':
      return (
        <label className={styles.check}>
          <input type="checkbox" checked={value === true} onChange={(e) => onChange(e.target.checked || undefined)} />
          <span>{name}</span>
        </label>
      )
    case 'i18n':
      return <I18nInput value={value} onChange={onChange} labelText={name} />
    case 'names':
    case 'texts':
      return (
        <label className={styles.field}>
          <span>{ts.inspector.list(name)}</span>
          <textarea rows={3} value={Array.isArray(value) ? value.join('\n') : ''}
            onChange={(e) => onChange(e.target.value === '' ? undefined : e.target.value.split('\n'))} />
        </label>
      )
    default:
      return (
        <label className={styles.field}>
          <span>{name}</span>
          <input value={typeof value === 'string' ? value : ''} onChange={(e) => onChange(e.target.value === '' ? undefined : e.target.value)}
            spellCheck={false} />
        </label>
      )
  }
}

/** A literal for an input, written as the type asks. */
function ValueInput({ type, value, onChange, name }: { type: string; value: unknown; onChange: (v: unknown) => void; name: string }) {
  const ts = t.server.studio
  const [raw, setRaw] = useState(() => (value === undefined ? '' : JSON.stringify(value)))
  const [bad, setBad] = useState(false)
  if (type === 'text' || type === 'any' || type === 'T') return <I18nInput value={value} onChange={onChange} labelText={name} />
  if (type === 'blocks' || type === 'exec') {
    return (
      <p className={styles.help}>
        {name} — {ts.inspector.linkOnly}
      </p>
    )
  }
  if (type === 'secret') {
    return (
      <label className={styles.field}>
        <span>{name}</span>
        <input value={typeof value === 'string' ? value : ''} onChange={(e) => onChange(e.target.value === '' ? undefined : e.target.value)} />
      </label>
    )
  }
  if (type === 'bool') {
    return (
      <label className={styles.check}>
        <input type="checkbox" checked={value === true} onChange={(e) => onChange(e.target.checked)} />
        <span>{name}</span>
      </label>
    )
  }
  if (type === 'number') {
    return (
      <label className={styles.field}>
        <span>{name}</span>
        <input type="number" value={typeof value === 'number' ? value : ''} onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))} />
      </label>
    )
  }
  return (
    <label className={styles.field}>
      <span>{ts.inspector.json(name, type)}</span>
      <textarea
        rows={2}
        value={raw}
        aria-invalid={bad || undefined}
        spellCheck={false}
        onChange={(e) => {
          setRaw(e.target.value)
          if (e.target.value === '') {
            setBad(false)
            onChange(undefined)
            return
          }
          try {
            onChange(JSON.parse(e.target.value))
            setBad(false)
          } catch {
            setBad(true)
          }
        }}
      />
    </label>
  )
}

export function Inspector({ node, info, card, scope, locale, onChange, onRemove, onUnlink, assets, doc, titleOf, stop, onStop, why, refs }: Props) {
  const ts = t.server.studio
  const tp = ts.panel
  const setConfig = (name: string, v: unknown) =>
    onChange((n) => {
      const config = { ...n.config }
      if (v === undefined) delete config[name]
      else config[name] = v
      return { ...n, config: Object.keys(config).length ? config : undefined }
    })
  const setValue = (name: string, v: unknown) =>
    onChange((n) => {
      const values = { ...n.values }
      if (v === undefined) delete values[name]
      else values[name] = v
      return { ...n, values: Object.keys(values).length ? values : undefined }
    })
  const linksIn = scope.links.filter((l) => l.to.startsWith(`${node.id}.`))
  const family = familyOf(card)
  const Icon = familyIcon[family]
  const role = roleOf(card, info ?? { inputs: [], outputs: [], exec_outputs: [], exec: false })
  const help = label(card?.help, locale)
  return (
    /* i18n-ignore: CSS values */
    <section className={own.inspector} aria-label={ts.inspector.title} style={{ ['--hue' as string]: hueOf(family) }}>
      <header className={own.head}>
        <span className={own.icon} aria-hidden="true">
          <Icon size={18} />
        </span>
        <div className={own.titles}>
          <h2 className={own.title}>{label(card?.label, locale) || node.card}</h2>
          <p className={own.meta}>
            <span className={own.chip}>{ts.workbench.roles[role]}</span>
            <code className={own.id}>{node.id}</code>
          </p>
        </div>
      </header>
      {(doc?.what || help) && <p className={own.lead}>{doc?.what ?? help}</p>}
      {info?.error && (
        <div className={own.problem} role="alert">
          <strong>{why?.text ?? info.error.message}</strong>
          {why?.fix && <span>{why.fix}</span>}
          {why?.detail && <small>{why.detail}</small>}
        </div>
      )}
      {!!card?.config?.length && (
        <section className={own.section}>
          <h3>{ts.inspector.settings}</h3>
          {card.config.map((f) => (
            <ConfigInput
              key={`${node.id}.${f.name}`}
              field={f}
              value={node.config?.[f.name]}
              onChange={(v) => setConfig(f.name, v)}
              assets={assets}
              choices={choicesFor(node.card, f.name, refs)}
            />
          ))}
        </section>
      )}
      {!!info?.inputs.length && (
        <section className={own.section}>
          <h3>{ts.workbench.sheet.inputs}</h3>
          {info.inputs.map((pin) => {
            const ref = `${node.id}.${pin.name}`
            const linked = linksIn.find((l) => l.to === ref)
            const kind = typeKind(pin.type).kind
            const name = pinLabel(pin.name, false, pin.type)
            if (linked) {
              return (
                <div key={ref} className={own.linked} data-type={kind}>
                  <span className={own.dot} aria-hidden="true" />
                  <span className={own.linkText}>{tp.linkedFrom(name, titleOf(pinOf(linked.from).node))}</span>
                  <button type="button" className={own.unlink} onClick={() => onUnlink(ref)} aria-label={`${tp.unlink} ${name}`} title={tp.unlink}>
                    <Unlink size={14} aria-hidden="true" />
                  </button>
                </div>
              )
            }
            return (
              <div key={ref} className={own.input} data-type={kind}>
                <ValueInput name={`${name}${pin.optional ? '' : ' *'} · ${typeLabel(pin.type)}`} type={pin.type} value={node.values?.[pin.name]} onChange={(v) => setValue(pin.name, v)} />
              </div>
            )
          })}
        </section>
      )}
      <label className={styles.field}>
        <span>{ts.inspector.comment}</span>
        <textarea data-comment rows={2} maxLength={500} value={node.comment ?? ''} onChange={(e) => onChange((n) => ({ ...n, comment: e.target.value || undefined }))} />
      </label>
      <footer className={own.foot}>
        <label className={own.stop}>
          <Switch checked={stop} onChange={onStop} size="sm" hue="var(--danger)" />
          <span>{tp.stop}</span>
        </label>
        <button type="button" className={own.remove} onClick={onRemove}>
          <Trash2 size={14} aria-hidden="true" />
          {tp.remove}
        </button>
      </footer>
    </section>
  )
}
