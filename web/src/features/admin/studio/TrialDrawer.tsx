import { useRef, useState } from 'react'
import { RotateCw, SlidersHorizontal, X } from 'lucide-react'
import { t } from '../../../i18n'
import { Button } from '../../../design/primitives/Button'
import { IconButton } from '../../../design/primitives/IconButton'
import type { Manifest, Trial, TrialRequest } from './api'
import type { Graph, GraphNode } from './model'
import { ItemPicker } from './ItemPicker'
import { Rendered } from './Rendered'
import { problemOf, useScreenActions, useTrial } from './trial'
import type { Shown } from './trial'
import styles from './TrialDrawer.module.css'

/*
 * « Essayer », as Unreal's Play: a drawer under the editor that stays open while
 * the module is written. On the left, what the module gives (the screen, drawn by
 * the site's own blocks, or its answer); on the right, the run card by card, its
 * requests and its log. It runs again a moment after each change.
 */

export type TrialStep = Trial['steps'][number]

type Props = {
  draft: string
  manifest: Manifest
  graph: Graph
  /** The settings the trials read, kept while the editor is open. */
  settings: Record<string, unknown>
  onSettings: (s: Record<string, unknown>) => void
  /** The screen the designer shows: its trial is the one offered. */
  surface?: string
  /** Pressed in the header: run again at once. */
  force: number
  /** The module does not pass yet: said instead of the server's refusal. */
  blocked: boolean
  stops: Set<string>
  onStep: (step: TrialStep | null) => void
  /** An event's name in words: the screen and what happens to it. */
  eventLabel: (n: GraphNode) => string
  /** A card's name, from its kind. */
  cardLabel: (kind: string) => string
  height: number
  onHeight: (h: number) => void
  onClose: () => void
}

const MIN = 180
const MAX = 720

const parse = (s: string): Record<string, unknown> | undefined => {
  if (!s.trim()) return undefined
  const v = JSON.parse(s)
  return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : undefined
}

export function TrialDrawer(p: Props) {
  const ts = t.server.studio.trial
  const tp = t.server.studio.preview
  const events = p.graph.nodes.filter((n) => n.card.startsWith('event.'))
  // i18n-ignore: a card kind
  const renderOf = (s?: string) => events.find((n) => n.card === 'event.surface_render' && n.config?.surface === s)
  // The event chosen here wins while the designer stays on the same screen.
  const [chosen, setChosen] = useState<{ under?: string; id: string } | null>(null)
  const event = events.find((n) => n.id === (chosen && chosen.under === p.surface ? chosen.id : undefined)) ?? renderOf(p.surface) ?? events[0]
  const kind = event?.card.slice('event.'.length) ?? ''
  const screenEvent = kind === 'surface_render' || kind === 'surface_action'
  const surface = (event?.config?.surface as string | undefined) ?? undefined
  // A screen of a work's page or of the player reads its work: chosen in plain view.
  const placement = p.manifest.surfaces?.find((x) => x.name === surface)?.placement
  // i18n-ignore: placements
  const aboutAWork = screenEvent && ['title', 'title.action', 'player'].includes(placement ?? '')

  const [client, setClient] = useState<'web' | 'tv'>('web')
  const [locale, setLocale] = useState('fr')
  const [audience, setAudience] = useState<'admin' | 'member'>('admin')
  const [live, setLive] = useState(true)
  const [advanced, setAdvanced] = useState(false)
  const [item, setItem] = useState<{ id: string; title: string } | null>(null)
  const [query, setQuery] = useState('')
  // A role's request: its fields, by the event's output names (* a secret).
  const fieldsOf: Record<string, string[]> = {
    transfer_add: ['magnet'],
    transfer_status: ['ref'],
    debrid_connect: ['login', 'password*'],
    debrid_unlock: ['token*', 'link'],
    debrid_submit: ['token*', 'magnet'],
    debrid_torrent: ['token*', 'ref'],
    subtitles_search: ['kind', 'title', 'year', 'imdb_id', 'season', 'episode', 'languages'],
    subtitles_fetch: ['id'],
    metadata_search: ['kind', 'title', 'year'],
    metadata_details: ['kind', 'id'],
    metadata_season: ['series_id', 'number'],
    metadata_find: ['kind', 'provider', 'id'],
    metadata_images: ['kind', 'id'],
    metadata_image: ['path', 'size'],
    metadata_videos: ['kind', 'id'],
    downloads_route: ['kind', 'source', 'debrid', 'route_torrents', 'route_hosters', 'client'],
    music_search: ['album', 'artist'],
    music_cover: ['kind', 'id'],
    tv_channels: [],
    tv_recordings: [],
    tv_recording: ['id'],
  }
  const roleFields = fieldsOf[kind] ?? []
  const [inputs, setInputs] = useState<Record<string, string>>({})
  const [position, setPosition] = useState('')
  const [params, setParamsText] = useState('')
  const [values, setValues] = useState('')
  // The screen's own parameters (a page opened with some), set by its links and filters.
  const [pageParams, setPageParams] = useState<Record<string, string>>({})
  const [at, setAt] = useState(-1)

  const missing = (p.manifest.settings ?? []).filter((s) => s.required && s.type !== 'bool' && String(p.settings[s.key] ?? s.default ?? '').trim() === '')
  let bad = false
  let req: TrialRequest | null = null
  if (event && !missing.length) {
    try {
      req = {
        draft: p.draft,
        event: kind as TrialRequest['event'],
        node: event.id,
        surface,
        action: event.config?.action as string | undefined,
        locale,
        audience,
        item_id: item?.id,
        position_ms: position ? Number(position) : undefined,
        params: {
          ...pageParams,
          ...(parse(params) as Record<string, string> | undefined),
        },
        values: parse(values),
        query: kind === 'search' ? query : undefined,
        inputs: roleFields.length ? Object.fromEntries(roleFields.map((f) => f.replace('*', '')).map((f) => [f, inputs[f] ?? ''])) : undefined,
      }
    } catch {
      bad = true
    }
  }
  // What the administrator would find: each setting's default, unless the trial sets another.
  const defaults = Object.fromEntries((p.manifest.settings ?? []).filter((s) => s.default !== undefined).map((s) => [s.key, s.default]))
  const doc = {
    draft: p.draft,
    manifest: p.manifest,
    graph: p.graph,
    settings: { ...defaults, ...p.settings },
  }
  const trial = useTrial(doc, req, live, 600, p.force)
  const res = trial.res
  const page = kind === 'surface_render' && res && !problemOf(res) ? (res.preview as Shown) : null
  const actions = useScreenActions(
    doc,
    { surface: surface ?? '', params: pageParams, locale, audience },
    (s, prm) => {
      const ev = renderOf(s)
      if (ev) setChosen({ under: p.surface, id: ev.id })
      setPageParams(prm)
    },
    trial.run,
  )

  const show = (i: number) => {
    setAt(i)
    p.onStep(res && i >= 0 ? res.steps[i] : null)
  }
  const nextStop = () => {
    if (!res) return
    const i = res.steps.findIndex((s, j) => j > at && p.stops.has(s.node))
    if (i >= 0) show(i)
  }

  // The drawer's height: dragged by its top edge, or with the arrows.
  const start = useRef<{ y: number; h: number } | null>(null)
  const setHeight = (h: number) => p.onHeight(Math.round(Math.min(MAX, Math.max(MIN, h))))

  const problem = bad ? ts.badJSON : p.blocked ? t.server.studio.state.fixFirst : trial.error || problemOf(res)
  const step = at >= 0 ? res?.steps[at] : undefined

  return (
    // i18n-ignore: CSS values
    <section className={styles.drawer} aria-label={ts.title} style={{ height: p.height }}>
      <div
        role="separator"
        aria-orientation="horizontal"
        aria-label={ts.resize}
        aria-valuemin={MIN}
        aria-valuemax={MAX}
        aria-valuenow={p.height}
        tabIndex={0}
        className={styles.grip}
        onPointerDown={(e) => {
          start.current = { y: e.clientY, h: p.height }
          e.currentTarget.setPointerCapture(e.pointerId)
        }}
        onPointerMove={(e) => start.current && setHeight(start.current.h - (e.clientY - start.current.y))}
        onPointerUp={() => (start.current = null)}
        onKeyDown={(e) => {
          if (e.key === 'ArrowUp') setHeight(p.height + 32)
          else if (e.key === 'ArrowDown') setHeight(p.height - 32)
          else return
          e.preventDefault()
        }}
      />
      <header className={styles.bar}>
        <h2 className={styles.title}>{ts.title}</h2>
        <label className={styles.field}>
          <span>{ts.event}</span>
          <select
            value={event?.id ?? ''}
            onChange={(e) => {
              setChosen({ under: p.surface, id: e.target.value })
              setPageParams({})
              setAt(-1)
              p.onStep(null)
            }}
          >
            {events.map((n) => (
              <option key={n.id} value={n.id}>
                {p.eventLabel(n)}
              </option>
            ))}
          </select>
        </label>
        {kind === 'surface_render' && (
          <div className={styles.segmented} role="group" aria-label={tp.client}>
            {(['web', 'tv'] as const).map((c) => (
              <button key={c} type="button" aria-pressed={client === c} onClick={() => setClient(c)}>
                {tp.clients[c]}
              </button>
            ))}
          </div>
        )}
        {aboutAWork && (
          <div className={styles.field}>
            <span>{ts.item}</span>
            <ItemPicker value={item} onChange={setItem} label={ts.item} />
          </div>
        )}
        {roleFields.map((f) => {
          const name = f.replace('*', '')
          return (
            <label key={name} className={styles.field}>
              <span>{ts.roleField[name as keyof typeof ts.roleField] ?? name}</span>
              <input
                type={f.endsWith('*') ? 'password' : 'text'}
                autoComplete="off"
                value={inputs[name] ?? ''}
                onChange={(e) => setInputs({ ...inputs, [name]: e.target.value })}
              />
            </label>
          )
        })}
        {kind === 'search' && (
          <label className={styles.field}>
            <span>{ts.query}</span>
            <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
        )}
        {screenEvent && (
          <>
            <label className={styles.field}>
              <span>{ts.locale}</span>
              <select value={locale} onChange={(e) => setLocale(e.target.value)}>
                <option value="fr">{ts.locales.fr}</option>
                <option value="en">{ts.locales.en}</option>
              </select>
            </label>
            <label className={styles.field}>
              <span>{ts.audience}</span>
              <select value={audience} onChange={(e) => setAudience(e.target.value as 'admin' | 'member')}>
                <option value="admin">{ts.audiences.admin}</option>
                <option value="member">{ts.audiences.member}</option>
              </select>
            </label>
          </>
        )}
        {(p.manifest.settings ?? []).map((s) => (
          <label key={s.key} className={s.type === 'bool' ? styles.check : styles.field}>
            {s.type !== 'bool' && <span>{s.label || s.key}</span>}
            <input
              id={`trial-setting-${s.key}`}
              type={s.type === 'secret' ? 'password' : s.type === 'int' ? 'number' : s.type === 'bool' ? 'checkbox' : 'text'}
              autoComplete="off"
              aria-invalid={missing.some((m) => m.key === s.key) || undefined}
              checked={s.type === 'bool' ? p.settings[s.key] === true : undefined}
              value={s.type === 'bool' ? undefined : String(p.settings[s.key] ?? s.default ?? '')}
              onChange={(e) =>
                p.onSettings({
                  ...p.settings,
                  [s.key]: s.type === 'bool' ? e.target.checked : s.type === 'int' ? Number(e.target.value) : e.target.value,
                })
              }
            />
            {s.type === 'bool' && <span>{s.label || s.key}</span>}
          </label>
        ))}
        <div className={styles.end}>
          <Button variant="ghost" size="sm" aria-expanded={advanced} onClick={() => setAdvanced(!advanced)}>
            <SlidersHorizontal size={14} aria-hidden="true" />
            {ts.advanced}
          </Button>
          <label className={styles.check} title={ts.liveHelp}>
            <input type="checkbox" checked={live} onChange={(e) => setLive(e.target.checked)} />
            <span>{ts.live}</span>
          </label>
          <Button variant="secondary" size="sm" onClick={trial.run} busy={trial.busy} disabled={!req}>
            <RotateCw size={14} aria-hidden="true" />
            {ts.again}
          </Button>
          {/* i18n-ignore: the tooltip's side */}
          <IconButton label={ts.close} size="sm" tooltip="top" onClick={p.onClose}>
            <X size={16} aria-hidden="true" />
          </IconButton>
        </div>
      </header>
      {advanced && (
        <div className={styles.advanced}>
          {!aboutAWork && (
            <div className={styles.field}>
              <span>{ts.item}</span>
              <ItemPicker value={item} onChange={setItem} label={ts.item} />
            </div>
          )}
          <label className={styles.field}>
            <span>{ts.position}</span>
            <input type="number" min={0} value={position} onChange={(e) => setPosition(e.target.value)} />
          </label>
          <label className={styles.field}>
            <span>{ts.params}</span>
            <input value={params} onChange={(e) => setParamsText(e.target.value)} spellCheck={false} />
          </label>
          {kind === 'surface_action' && (
            <label className={styles.field}>
              <span>{ts.values}</span>
              <input value={values} onChange={(e) => setValues(e.target.value)} spellCheck={false} />
            </label>
          )}
        </div>
      )}
      <div className={styles.body}>
        <div className={styles.view}>
          {!event ? (
            <p className={styles.help}>{ts.noEvent}</p>
          ) : missing.length ? (
            <div className={styles.needs}>
              <p>{ts.needs(missing.map((m) => m.label || m.key).join(', '))}</p>
              <Button variant="secondary" size="sm" onClick={() => document.getElementById(`trial-setting-${missing[0].key}`)?.focus()}>
                {ts.fill(missing[0].label || missing[0].key)}
              </Button>
            </div>
          ) : problem ? (
            <p className={styles.problem} role="alert">
              {problem}
            </p>
          ) : page ? (
            <Rendered page={page} client={client} actions={actions} params={pageParams} setParams={setPageParams} reading={trial.busy} />
          ) : res ? (
            <div className={styles.answer}>
              <h3>{ts.answer}</h3>
              <pre>{JSON.stringify(res.preview ?? res.result ?? null, null, 1)}</pre>
            </div>
          ) : (
            <p className={styles.help}>{trial.busy ? ts.running : ts.waiting}</p>
          )}
        </div>
        <div className={styles.run} aria-live="polite">
          {res ? (
            <>
              <p className={`${styles.summary} tabular`}>{ts.summary(res.steps.length, res.requests.length, res.duration_ms)}</p>
              {!!res.steps.length && (
                <div className={styles.stepper}>
                  <Button variant="secondary" size="sm" onClick={() => show(Math.max(-1, at - 1))} disabled={at < 0}>
                    {ts.previous}
                  </Button>
                  <span className="tabular">{at >= 0 ? ts.step(at + 1, res.steps.length) : ts.notStepping}</span>
                  <Button variant="secondary" size="sm" onClick={() => show(Math.min(res.steps.length - 1, at + 1))} disabled={at >= res.steps.length - 1}>
                    {ts.next}
                  </Button>
                  {!!p.stops.size && (
                    <Button variant="ghost" size="sm" onClick={nextStop}>
                      {ts.nextStop}
                    </Button>
                  )}
                </div>
              )}
              {step && (
                <div className={styles.stepBox}>
                  <p>
                    <strong>{p.cardLabel(step.card)}</strong> <code>{step.node}</code>
                  </p>
                  {step.error && <p className={styles.problem}>{step.error}</p>}
                  {step.outputs && <pre>{JSON.stringify(step.outputs, null, 1)}</pre>}
                </div>
              )}
              {!!res.requests.length && (
                <details>
                  <summary>{ts.requestsN(res.requests.length)}</summary>
                  <ul className={styles.plain}>
                    {res.requests.map((r, i) => (
                      <li key={i}>
                        <code>
                          {r.method} {r.host}
                          {r.path}
                        </code>{' '}
                        <span className={r.status && r.status < 400 ? styles.ok : styles.bad}>{r.status ?? r.error}</span>
                      </li>
                    ))}
                  </ul>
                </details>
              )}
              {!!res.logs.length && (
                <details open>
                  <summary>{ts.logN(res.logs.length)}</summary>
                  <ul className={styles.plain}>
                    {res.logs.map((l, i) => (
                      <li key={i}>
                        <code>{l.level}</code> {l.message}
                      </li>
                    ))}
                  </ul>
                </details>
              )}
            </>
          ) : (
            <p className={styles.help}>{ts.runHelp}</p>
          )}
        </div>
      </div>
    </section>
  )
}
