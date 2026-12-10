import { ArrowDown, ArrowUp } from 'lucide-react'
import { useState } from 'react'
import { errorText } from '../../api/errors'
import { transcodePlacementApi, transcodePlacementResource } from '../../api/resources/admin'
import { at, mutate, put, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { IconButton } from '../../design/primitives/IconButton'
import { Segmented } from '../../design/primitives/Segmented'
import { Switch } from '../../design/primitives/Switch'
import { formatBytes, formatNumber, t } from '../../i18n'
import styles from './LiveServerPage.module.css'
import own from './TranscodeChains.module.css'
import { refreshTranscoding } from './transcodeRefresh'
import {
  effectiveOrder,
  mostPlaces,
  moveInOrder,
  parseMaxEncodes,
  withEnabled,
  withMaxEncodes,
  type ChainView,
  type Placement,
  type PlacementView,
} from './transcodePlacement'

type Mode = 'one' | 'all'

/**
 * Transcoding on several cards at once (ADR 0061 § 6): the mode, every chain
 * found with its load and what it alone does, the preference order and what
 * happens when a card is full. Each change is saved at once.
 */
export function TranscodeChains() {
  const view = useResource(transcodePlacementResource)
  const [error, setError] = useState('')
  const tp = t.server.placement
  const v = view.data
  if (!v) return null
  const s = v.settings

  const save = (next: Placement) => {
    setError('')
    mutate(() => transcodePlacementApi.save(next), {
      optimistic: [{ target: at(transcodePlacementResource), update: (c) => ({ ...(c as PlacementView), settings: next }) }],
    })
      .then((r) => {
        put(transcodePlacementResource, [], r)
        refreshTranscoding()
      })
      .catch((e) => setError(errorText(e, 'general')))
  }

  const byName = new Map(v.chains.map((c) => [c.name, c]))
  const nameOf = (n: string) => byName.get(n)?.label ?? n
  const order = effectiveOrder(v)
  const custom = (s.order ?? []).length > 0

  return (
    <section className={styles.section} aria-labelledby="transcode-chains">
      <header className={styles.sectionHead}>
        <h2 id="transcode-chains">{tp.title}</h2>
        <p>{tp.hint}</p>
      </header>

      <Segmented<Mode>
        label={tp.modeLabel}
        value={s.all_cards ? 'all' : 'one'}
        onChange={(m) => save({ ...s, all_cards: m === 'all' })}
        options={[
          { id: 'one', label: tp.oneCard },
          { id: 'all', label: tp.allCards },
        ]}
      />
      {!v.saved && <p className={own.note}>{tp.defaults}</p>}

      <h3 className={own.subhead}>{tp.chainsTitle}</h3>
      <p className={own.note}>{s.all_cards ? tp.chainsHint : tp.chainsOneCard}</p>
      {v.chains.length === 0 ? (
        <p className={own.note}>{tp.none}</p>
      ) : (
        <ul className={own.chains}>
          {v.chains.map((c) => (
            <Chain key={c.name} c={c} settings={s} onSave={save} />
          ))}
        </ul>
      )}

      <div className={own.group} data-dim={!s.all_cards || undefined}>
        <h3 className={own.subhead}>{tp.orderTitle}</h3>
        <p className={own.note}>{tp.orderHint}</p>
        <ol className={own.order} aria-label={tp.orderLabel}>
          {order.map((name, i) => (
            <li key={name}>
              <span className={own.rank} aria-hidden="true">
                {i + 1}
              </span>
              <span className={own.orderName}>{nameOf(name)}</span>
              <IconButton size="sm" label={tp.up(nameOf(name))} disabled={i === 0} onClick={() => save({ ...s, order: moveInOrder(order, i, -1) })}>
                <ArrowUp size={16} aria-hidden="true" />
              </IconButton>
              <IconButton
                size="sm"
                label={tp.down(nameOf(name))}
                disabled={i === order.length - 1}
                onClick={() => save({ ...s, order: moveInOrder(order, i, 1) })}
              >
                <ArrowDown size={16} aria-hidden="true" />
              </IconButton>
            </li>
          ))}
        </ol>
        <Button variant="secondary" size="sm" disabled={!custom} onClick={() => save({ ...s, order: [] })}>
          {tp.resetOrder}
        </Button>
      </div>

      <h3 className={own.subhead}>{tp.optionsTitle}</h3>
      <div className={own.options}>
        <Toggle dim={!s.all_cards} label={tp.reserve} hint={tp.reserveHint} checked={s.reserve} onChange={(on) => save({ ...s, reserve: on })} />
        <Toggle dim={!s.all_cards} label={tp.processor} checked={s.processor} onChange={(on) => save({ ...s, processor: on })} />
      </div>

      <p className={own.note}>{tp.applies}</p>
      {error && (
        <p className={styles.wait} role="alert">
          {error}
        </p>
      )}
    </section>
  )
}

function Toggle({ label, hint, checked, onChange, dim }: { label: string; hint?: string; checked: boolean; onChange: (on: boolean) => void; dim?: boolean }) {
  return (
    <label className={own.toggle} data-dim={dim || undefined}>
      <Switch checked={checked} onChange={onChange} />
      <span>
        <span className={own.toggleLabel}>{label}</span>
        {hint && <span className={own.note}>{hint}</span>}
      </span>
    </label>
  )
}

function Chain({ c, settings, onSave }: { c: ChainView; settings: Placement; onSave: (p: Placement) => void }) {
  const tp = t.server.placement
  const saved = settings.max_encodes?.[c.name]
  const [draft, setDraft] = useState<string | null>(null)
  const text = draft ?? (saved ? String(saved) : '')
  const most = mostPlaces(c)
  const benched = c.max_places > 0
  const parsed = parseMaxEncodes(text, most)
  const used = formatBytes(c.memory_used_bytes)
  const memory = c.system_memory
    ? c.free_system_bytes !== undefined
      ? tp.memoryFree(used, formatBytes(c.free_system_bytes))
      : tp.memoryUncounted(used)
    : c.memory_budget_bytes !== undefined
      ? tp.memoryValue(used, formatBytes(c.memory_budget_bytes))
      : tp.memoryUncounted(used)
  const exclusive = new Set(c.exclusives)
  const ability = (code: string) => tp.abilityNames[code] ?? code
  const id = `chain-max-${c.name.replace(/[^a-zA-Z0-9]/g, '-')}`

  const commit = () => {
    if (draft === null) return
    if (parsed === undefined) return
    setDraft(null)
    if ((parsed ?? undefined) !== saved) onSave(withMaxEncodes(settings, c.name, parsed))
  }

  return (
    <li className={own.chain} data-off={!c.enabled || undefined}>
      <div className={own.chainHead}>
        <div>
          <b className={own.chainName}>{c.label}</b>
          <span className={own.meta}>
            {[tp.kinds[c.kind] ?? c.kind, c.driver && tp.driver(c.driver), c.integrated ? tp.integrated : tp.dedicated].filter(Boolean).join(' · ')}
          </span>
        </div>
        <span className={own.state} data-awake={c.awake || undefined}>
          {c.awake ? tp.awake : tp.asleep}
        </span>
      </div>

      <dl className={own.facts}>
        <div>
          <dt>{tp.load}</dt>
          <dd title={tp.loadUnit}>{c.capacity === null ? '—' : tp.loadValue(formatNumber(c.load, 2), formatNumber(c.capacity, 2))}</dd>
        </div>
        <div>
          <dt>{tp.runs}</dt>
          <dd>
            {tp.runsValue(c.runs, c.max_runs)}
            {c.hybrid > 0 && ` (${tp.hybridRuns(c.hybrid)})`}
          </dd>
        </div>
        <div>
          <dt>{tp.memory}</dt>
          <dd>{memory}</dd>
        </div>
      </dl>

      <div className={own.abilities}>
        <span className={own.factLabel}>{tp.abilities}</span>
        <ul className={own.chips}>
          {c.abilities.length === 0 && <li>{tp.noAbilities}</li>}
          {c.abilities.map((a) => (
            <li key={a} data-exclusive={exclusive.has(a) || undefined}>
              {ability(a)}
            </li>
          ))}
        </ul>
      </div>
      {c.exclusives.length > 0 && (
        <p className={own.exclusive}>
          <b>{tp.exclusives}</b> {c.exclusives.map(ability).join(', ')}
        </p>
      )}

      <div className={own.controls}>
        <label className={own.toggle}>
          <Switch checked={!(settings.disabled ?? []).includes(c.name)} onChange={(on) => onSave(withEnabled(settings, c.name, on))} label={tp.useLabel(c.label)} />
          <span className={own.toggleLabel} aria-hidden="true">
            {tp.use}
          </span>
        </label>
        <span className={own.max}>
          <label htmlFor={id} className={own.toggleLabel}>
            {tp.maxEncodes}
          </label>
          <input
            id={id}
            className={own.number}
            type="number"
            inputMode="numeric"
            min={1}
            max={most}
            step={1}
            placeholder={String(c.measured_max_encodes)}
            value={text}
            aria-invalid={parsed === undefined || undefined}
            aria-describedby={`${id}-hint`}
            onChange={(e) => setDraft(e.target.value)}
            onBlur={commit}
            onKeyDown={(e) => {
              if (e.key === 'Enter') commit()
            }}
          />
          <span id={`${id}-hint`} className={own.note} role={parsed === undefined ? 'alert' : undefined}>
            {parsed === undefined
              ? benched
                ? tp.maxEncodesBadBenched(most)
                : tp.maxEncodesBad
              : benched
                ? tp.maxEncodesHintBenched(c.measured_max_encodes, most)
                : tp.maxEncodesHint(c.measured_max_encodes)}
          </span>
          {c.sharing && (
            <span className={own.note}>{c.sharing === 'helps' ? tp.sharingHelps(c.sharing_viewers ?? 0) : tp.sharingNoGain}</span>
          )}
        </span>
      </div>
    </li>
  )
}
