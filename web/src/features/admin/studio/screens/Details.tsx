import type { ReactNode } from 'react'
import { ArrowDown, ArrowUp, Copy, Link2, Plus, Trash2, Unlink2, Workflow, X } from 'lucide-react'
import { t } from '../../../../i18n'
import { Switch } from '../../../../design/primitives/Switch'
import type { Param, Screen, Widget, WidgetSpec } from '../model'
import { typeKind, typeLabel } from '../pins'
import { bindOf } from './tree'
import styles from './Designer.module.css'

/*
 * The details of the chosen block: each property written by hand or bound to a
 * value of the screen (or to the element being repeated), its repetition, its
 * image and its action. With nothing chosen, the screen itself: its title, the
 * values the logic gives it, and the way to that logic.
 */

type Scope = Param[]

/** The values a property of this kind may be bound to: plain ones, and records whose field is to be named. */
function options(scope: Scope, kind: string) {
  const fitsType = (type: string) => {
    if (type === 'any' || type === 'json' || type === 'record') return true
    const k = typeKind(type).kind
    // Whether a widget shows reads any value, a list too: is it empty?
    if (typeKind(type).list) return kind === 'visible'
    switch (kind) {
      case 'text':
        return ['text', 'number', 'date', 'item'].includes(k)
      case 'number':
        return k === 'number'
      case 'bool':
        return k === 'bool'
      case 'item':
        return k === 'item' || k === 'text'
      case 'any':
      case 'visible':
        return true
      // A tone, computed like the block cards take it.
      case 'enum':
        return k === 'text'
    }
    return false
  }
  return scope.filter((v) => fitsType(v.type)).map((v) => ({ ...v, record: v.type === 'record' || v.type === 'json' || v.type === 'any' }))
}

/** The control of a binding: which value, and which field of a record. */
function BindPicker({ value, onChange, scope, kind }: { value: string; onChange: (path: string) => void; scope: Scope; kind: string }) {
  const tw = t.server.studio.designer
  const opts = options(scope, kind)
  const [name, field] = value.split('.', 2) as [string, string | undefined]
  const chosen = opts.find((o) => o.name === name)
  if (!opts.length) return <p className={styles.help}>{tw.noValue}</p>
  return (
    <div className={styles.bind}>
      <select value={chosen ? name : ''} onChange={(e) => onChange(e.target.value)} aria-label={tw.bindTo}>
        <option value="" disabled>
          {tw.chooseValue}
        </option>
        {opts.map((o) => (
          <option key={o.name} value={o.name}>
            {o.name} · {typeLabel(o.type)}
          </option>
        ))}
      </select>
      {chosen?.record && (
        <input value={field ?? ''} onChange={(e) => onChange(e.target.value ? `${name}.${e.target.value.replace(/[^A-Za-z0-9_]/g, '')}` : name)} placeholder={tw.fieldHint} aria-label={tw.field} spellCheck={false} />
      )}
    </div>
  )
}

/** A written text: one, or one per language. */
function TextInput({ value, onChange, label }: { value: unknown; onChange: (v: unknown) => void; label: string }) {
  const tw = t.server.studio.designer
  const per = !!value && typeof value === 'object'
  const texts = per ? (value as Record<string, string>) : { fr: typeof value === 'string' ? value : '' }
  return (
    <div className={styles.texts}>
      {per ? (
        ['fr', 'en'].map((lang) => (
          <input key={lang} value={texts[lang] ?? ''} onChange={(e) => onChange({ ...texts, [lang]: e.target.value })} aria-label={`${label} (${lang})`} placeholder={lang} />
        ))
      ) : (
        <input value={texts.fr ?? ''} onChange={(e) => onChange(e.target.value)} aria-label={label} />
      )}
      <button type="button" className={styles.linkish} onClick={() => onChange(per ? (texts.fr ?? '') : { fr: texts.fr ?? '', en: '' })}>
        {per ? tw.oneText : tw.perLanguage}
      </button>
    </div>
  )
}

type PropSpec = WidgetSpec['props'][number]

type PropProps = {
  spec: PropSpec
  value: unknown
  onChange: (v: unknown) => void
  scope: Scope
  lang: string
  assets: string[]
  surfaces: string[]
  /** Whether the logic answers an action of this screen. */
  handled: (action: string) => boolean
  onHandler: (action: string) => void
}

function PropEditor({ spec, value, onChange, scope, lang, assets, surfaces, handled, onHandler }: PropProps) {
  const tw = t.server.studio.designer
  const label = (spec.label[lang] ?? spec.label.fr ?? spec.name) + (spec.required ? ' *' : '')
  const bound = bindOf(value)
  const bindable = ['text', 'number', 'bool', 'any'].includes(spec.kind) || (spec.kind === 'enum' && spec.name === 'tone')
  const head = (
    <div className={styles.propHead}>
      <span>{label}</span>
      {bindable && (
        <button
          type="button"
          className={styles.bindToggle}
          data-on={bound !== null || undefined}
          onClick={() => onChange(bound !== null ? undefined : { bind: options(scope, spec.kind)[0]?.name ?? '' })}
          title={bound !== null ? tw.unbind : tw.bind}
          aria-label={bound !== null ? tw.unbind : tw.bind}
          aria-pressed={bound !== null}
        >
          {bound !== null ? <Unlink2 size={13} aria-hidden="true" /> : <Link2 size={13} aria-hidden="true" />}
          {bound !== null ? tw.bound : tw.written}
        </button>
      )}
    </div>
  )
  if (bound !== null) {
    return (
      <div className={styles.prop}>
        {head}
        <BindPicker value={bound} onChange={(path) => onChange({ bind: path })} scope={scope} kind={spec.kind} />
      </div>
    )
  }
  let control: ReactNode
  switch (spec.kind) {
    case 'text':
      control = <TextInput value={value} onChange={(v) => onChange(v === '' ? undefined : v)} label={label} />
      break
    case 'number':
      control = <input type="number" value={typeof value === 'number' ? value : ''} onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))} aria-label={label} />
      break
    case 'bool':
      control = <Switch checked={value === true} onChange={(on) => onChange(on || undefined)} label={label} size="sm" />
      break
    case 'any':
      control = <input value={value === undefined ? '' : String(value)} onChange={(e) => onChange(e.target.value === '' ? undefined : e.target.value)} aria-label={label} />
      break
    case 'enum':
      control = (
        <select value={typeof value === 'string' ? value : ''} onChange={(e) => onChange(e.target.value || undefined)} aria-label={label}>
          {!spec.required && <option value="">—</option>}
          {spec.enum?.map((o) => (
            <option key={o} value={o}>
              {o}
            </option>
          ))}
        </select>
      )
      break
    case 'name':
      control = <input value={typeof value === 'string' ? value : ''} onChange={(e) => onChange(e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '_'))} aria-label={label} spellCheck={false} />
      break
    case 'image': {
      const v = (value ?? {}) as { asset?: string; item?: { bind?: string } }
      const mode = v.asset !== undefined ? 'asset' : v.item ? 'item' : 'none'
      control = (
        <div className={styles.stackSmall}>
          <select
            value={mode}
            onChange={(e) =>
              onChange(e.target.value === 'asset' ? { asset: assets[0] ?? '' } : e.target.value === 'item' ? { item: { bind: options(scope, 'item')[0]?.name ?? '' } } : undefined)
            }
            aria-label={label}
          >
            {(['none', 'asset', 'item'] as const).map((m) => (
              <option key={m} value={m}>
                {tw.image[m]}
              </option>
            ))}
          </select>
          {mode === 'asset' && (
            <select value={v.asset} onChange={(e) => onChange({ asset: e.target.value })} aria-label={tw.image.asset}>
              {assets.map((a) => (
                <option key={a}>{a}</option>
              ))}
            </select>
          )}
          {mode === 'item' && <BindPicker value={v.item?.bind ?? ''} onChange={(path) => onChange({ item: { bind: path } })} scope={scope} kind="item" />}
        </div>
      )
      break
    }
    case 'action': {
      const a = (value ?? {}) as { invoke?: string; open_surface?: string; open_item?: { bind?: string }; play?: { bind?: string }; confirm?: unknown; destructive?: boolean }
      const kind = a.invoke !== undefined ? 'invoke' : a.open_surface !== undefined ? 'open_surface' : a.open_item ? 'open_item' : a.play ? 'play' : spec.required ? 'invoke' : 'none'
      const kinds = spec.name === 'submit_action' ? (['invoke'] as const) : (['invoke', 'open_surface', 'open_item', 'play'] as const)
      control = (
        <div className={styles.stackSmall}>
          <select
            value={kind}
            onChange={(e) => {
              const k = e.target.value
              const first = options(scope, 'item')[0]?.name ?? ''
              onChange(k === 'none' ? undefined : k === 'invoke' ? { invoke: 'action' } : k === 'open_surface' ? { open_surface: surfaces[0] ?? '' } : { [k]: { bind: first } })
            }}
            aria-label={tw.action.kind}
          >
            {!spec.required && <option value="none">{tw.action.none}</option>}
            {kinds.map((k) => (
              <option key={k} value={k}>
                {tw.action[k]}
              </option>
            ))}
          </select>
          {kind === 'invoke' && (
            <>
              <input value={a.invoke ?? ''} onChange={(e) => onChange({ ...a, invoke: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '_') })} aria-label={tw.actionName} spellCheck={false} />
              {a.invoke && handled(a.invoke) ? (
                <p className={styles.ok}>{tw.handled}</p>
              ) : (
                <div className={styles.warn}>
                  <span>{tw.unhandled}</span>
                  {a.invoke && (
                    <button type="button" className={styles.smallButton} onClick={() => onHandler(a.invoke!)}>
                      <Workflow size={13} aria-hidden="true" />
                      {tw.createHandler}
                    </button>
                  )}
                </div>
              )}
              {spec.name !== 'submit_action' && (
                <>
                  <span className={styles.subLabel}>{tw.confirm}</span>
                  <TextInput value={a.confirm} onChange={(v) => onChange({ ...a, confirm: v === '' ? undefined : v })} label={tw.confirm} />
                  <label className={styles.inline}>
                    <Switch checked={!!a.destructive} onChange={(on) => onChange({ ...a, destructive: on || undefined })} size="sm" />
                    <span>{tw.destructive}</span>
                  </label>
                </>
              )}
            </>
          )}
          {kind === 'open_surface' && (
            <select value={a.open_surface} onChange={(e) => onChange({ open_surface: e.target.value })} aria-label={tw.actionPage}>
              {surfaces.map((s) => (
                <option key={s}>{s}</option>
              ))}
            </select>
          )}
          {(kind === 'open_item' || kind === 'play') && (
            <BindPicker value={(a[kind] as { bind?: string })?.bind ?? ''} onChange={(path) => onChange({ [kind]: { bind: path } })} scope={scope} kind="item" />
          )}
        </div>
      )
      break
    }
  }
  return (
    <div className={styles.prop}>
      {head}
      {control}
    </div>
  )
}

type WidgetDetailsProps = {
  widget: Widget
  spec: WidgetSpec
  /** The values readable at this block: the screen's, and the elements repeated above it. */
  scope: Scope
  /** The lists it may repeat on (those readable above it). */
  lists: Scope
  lang: string
  assets: string[]
  surfaces: string[]
  handled: (action: string) => boolean
  onHandler: (action: string) => void
  onChange: (w: Widget) => void
  onRemove: () => void
  onDuplicate: () => void
  onMove: (by: -1 | 1) => void
}

export function WidgetDetails(p: WidgetDetailsProps) {
  const tw = t.server.studio.designer
  const set = (name: string, v: unknown) => {
    const props = { ...p.widget.props }
    if (v === undefined) delete props[name]
    else props[name] = v
    p.onChange({ ...p.widget, props })
  }
  // Its own repeated element is readable by its properties.
  const own = p.widget.repeat ? [...p.scope, { name: p.widget.repeat.as, type: elemOf(p.lists.find((l) => l.name === p.widget.repeat!.over)?.type) }] : p.scope
  return (
    <div className={styles.details}>
      <header className={styles.detailsHead}>
        <h3>{p.spec.label[p.lang] ?? p.spec.label.fr}</h3>
        <code>{p.widget.id}</code>
        <div className={styles.detailsTools}>
          <button type="button" onClick={() => p.onMove(-1)} aria-label={tw.up} title={tw.up}>
            <ArrowUp size={14} aria-hidden="true" />
          </button>
          <button type="button" onClick={() => p.onMove(1)} aria-label={tw.down} title={tw.down}>
            <ArrowDown size={14} aria-hidden="true" />
          </button>
          <button type="button" onClick={p.onDuplicate} aria-label={tw.duplicate} title={tw.duplicate}>
            <Copy size={14} aria-hidden="true" />
          </button>
          <button type="button" onClick={p.onRemove} aria-label={tw.remove} title={tw.remove} data-danger>
            <Trash2 size={14} aria-hidden="true" />
          </button>
        </div>
      </header>
      {p.spec.help && <p className={styles.help}>{p.spec.help[p.lang] ?? p.spec.help.fr}</p>}
      {!p.spec.root && (
        <div className={styles.repeatBox}>
          <label className={styles.inline}>
            <Switch
              checked={!!p.widget.repeat}
              onChange={(on) => p.onChange({ ...p.widget, repeat: on ? { over: p.lists[0]?.name ?? '', as: singular(p.lists[0]?.name) } : undefined })}
              size="sm"
              disabled={!p.lists.length && !p.widget.repeat}
            />
            <span>{tw.repeat}</span>
          </label>
          {p.widget.repeat ? (
            <div className={styles.grid2}>
              <label>
                <span>{tw.repeatOn}</span>
                <select value={p.widget.repeat.over} onChange={(e) => p.onChange({ ...p.widget, repeat: { ...p.widget.repeat!, over: e.target.value } })}>
                  {p.lists.map((l) => (
                    <option key={l.name} value={l.name}>
                      {l.name}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                <span>{tw.repeatAs}</span>
                <input value={p.widget.repeat.as} onChange={(e) => p.onChange({ ...p.widget, repeat: { ...p.widget.repeat!, as: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '_') } })} spellCheck={false} />
              </label>
            </div>
          ) : (
            <p className={styles.help}>{p.lists.length ? tw.repeatHelp : tw.noList}</p>
          )}
        </div>
      )}
      <div className={styles.repeatBox}>
        <label className={styles.inline}>
          <Switch
            checked={!!p.widget.visible}
            onChange={(on) => p.onChange({ ...p.widget, visible: on ? { bind: options(own, 'visible')[0]?.name ?? '' } : undefined })}
            size="sm"
            disabled={!options(own, 'visible').length && !p.widget.visible}
          />
          <span>{tw.visibleIf}</span>
        </label>
        {p.widget.visible ? (
          <div className={styles.grid2}>
            <BindPicker value={p.widget.visible.bind} onChange={(path) => p.onChange({ ...p.widget, visible: { ...p.widget.visible!, bind: path } })} scope={own} kind="visible" />
            <select
              value={p.widget.visible.not ? 'not' : 'set'}
              onChange={(e) => p.onChange({ ...p.widget, visible: { bind: p.widget.visible!.bind, ...(e.target.value === 'not' ? { not: true } : {}) } })}
              aria-label={tw.visibleWhen}
            >
              <option value="set">{tw.visibleSet}</option>
              <option value="not">{tw.visibleNotSet}</option>
            </select>
          </div>
        ) : (
          <p className={styles.help}>{tw.visibleHelp}</p>
        )}
      </div>
      {p.spec.props.map((s) => (
        <PropEditor
          key={s.name}
          spec={s}
          value={p.widget.props?.[s.name]}
          onChange={(v) => set(s.name, v)}
          scope={own}
          lang={p.lang}
          assets={p.assets}
          surfaces={p.surfaces}
          handled={p.handled}
          onHandler={p.onHandler}
        />
      ))}
    </div>
  )
}

/** The name of one element of a list: « articles » → « article ». */
const singular = (list?: string) => (list && list.length > 3 && list.endsWith('s') ? list.slice(0, -1) : 'element')

const elemOf = (type?: string) => (type?.startsWith('list<') ? type.slice(5, -1) : 'any')

// The types a value of the screen may have.
// i18n-ignore: types of the format
const TYPES = ['text', 'number', 'bool', 'date', 'item', 'record', 'json', 'list<text>', 'list<number>', 'list<record>', 'list<item>']

export function ScreenSettings({
  screen,
  lang,
  onChange,
  logicExists,
  onLogic,
  samples,
  own,
  onSample,
}: {
  screen: Screen
  lang: string
  onChange: (s: Screen) => void
  logicExists: boolean
  onLogic: () => void
  /** The examples shown, when they are; the author writes those of plain values. */
  samples?: Record<string, unknown> | null
  own?: Record<string, unknown>
  onSample?: (name: string, v: unknown) => void
}) {
  const tw = t.server.studio.designer
  const values = screen.values ?? []
  const setValues = (v: Param[]) => onChange({ ...screen, values: v })
  return (
    <div className={styles.details}>
      <header className={styles.detailsHead}>
        <h3>{tw.screenSettings}</h3>
      </header>
      <PropEditor
        spec={{ name: 'title', kind: 'text', label: { fr: tw.screenTitle, en: tw.screenTitle } }}
        value={screen.title}
        onChange={(v) => onChange({ ...screen, title: v })}
        scope={values}
        lang={lang}
        assets={[]}
        surfaces={[]}
        handled={() => true}
        onHandler={() => {}}
      />
      <div className={styles.prop}>
        <div className={styles.propHead}>
          <span>{tw.values}</span>
        </div>
        <p className={styles.help}>{tw.valuesHelp}</p>
        <ul className={styles.values}>
          {values.map((v, i) => (
            <li key={i}>
              <input
                value={v.name}
                onChange={(e) => setValues(values.map((x, j) => (j === i ? { ...x, name: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '_') } : x)))}
                aria-label={tw.valueName}
                spellCheck={false}
              />
              <select value={v.type} onChange={(e) => setValues(values.map((x, j) => (j === i ? { ...x, type: e.target.value } : x)))} aria-label={tw.valueType}>
                {TYPES.map((ty) => (
                  <option key={ty} value={ty}>
                    {typeLabel(ty)}
                  </option>
                ))}
              </select>
              <button type="button" onClick={() => setValues(values.filter((_, j) => j !== i))} aria-label={tw.removeValue(v.name)} title={tw.removeValue(v.name)}>
                <X size={14} aria-hidden="true" />
              </button>
              {samples && (v.type === 'text' || v.type === 'number') && (
                <input
                  className={styles.sampleInput}
                  type={v.type === 'number' ? 'number' : 'text'}
                  value={String((own && v.name in own ? own[v.name] : samples[v.name]) ?? '')}
                  onChange={(e) => onSample?.(v.name, v.type === 'number' ? (e.target.value === '' ? undefined : Number(e.target.value)) : e.target.value)}
                  aria-label={`${tw.example} : ${v.name}`}
                  placeholder={tw.example}
                />
              )}
            </li>
          ))}
        </ul>
        <button
          type="button"
          className={styles.smallButton}
          onClick={() => {
            let n = values.length + 1
            while (values.some((v) => v.name === `valeur_${n}`)) n++
            setValues([...values, { name: `valeur_${n}`, type: 'text' }])
          }}
        >
          <Plus size={13} aria-hidden="true" />
          {tw.addValue}
        </button>
      </div>
      <div className={styles.logicBox}>
        <button type="button" className={styles.logicButton} onClick={onLogic}>
          <Workflow size={16} aria-hidden="true" />
          {logicExists ? tw.logic : tw.logicCreate}
        </button>
        {!logicExists && <p className={styles.help}>{tw.logicHelp}</p>}
      </div>
    </div>
  )
}
