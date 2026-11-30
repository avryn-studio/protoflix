import { useEffect, useState } from 'react'
import { AlignLeft, AppWindow, BarChart3, ChevronRight, CircleAlert, FormInput, GalleryHorizontal, LayoutList, MousePointerClick, PanelTop, PencilRuler, SquareStack, TextCursorInput, ToggleLeft, Plus } from 'lucide-react'
import type { ComponentType } from 'react'
import type { LucideProps } from 'lucide-react'
import { t } from '../../../../i18n'
import type { Manifest } from '../api'
import type { Graph, Param, Screen, Widget, WidgetSpec } from '../model'
import { DesignView } from './DesignView'
import { SplitPane } from '../SplitPane'
import { SurfaceForm } from './SurfaceForm'
import { newSurface } from './surfaces'
import { LogicScreen } from './LogicScreen'
import type { Drag } from './DesignView'
import { ScreenSettings, WidgetDetails } from './Details'
import { accepts, cloneWidget, find, insert, makeWidget, move, placeOf, remove, ROOT, update } from './tree'
import type { Place } from './tree'
import { makeSamples, readOwnSamples, writeOwnSamples } from './samples'
import type { Samples } from './samples'
import styles from './Designer.module.css'

/*
 * The Screens tab (ADR 0037), as Unreal's widget designer: the module's screens,
 * the palette and the hierarchy on the left; the screen in the middle, where
 * blocks are dragged, chosen and ordered; the chosen block's details on the right.
 * The logic gives each screen its values; the way to it is one click away.
 */

// i18n-ignore: kinds of widgets
const ICONS: Record<string, ComponentType<LucideProps>> = {
  section: PanelTop,
  text: AlignLeft,
  notice: CircleAlert,
  empty: AppWindow,
  list: LayoutList,
  row: ChevronRight,
  cards: GalleryHorizontal,
  card: SquareStack,
  stats: BarChart3,
  stat: BarChart3,
  actions: MousePointerClick,
  button: MousePointerClick,
  form: FormInput,
  field: TextCursorInput,
  choice: ToggleLeft,
}

// i18n-ignore: kinds of widgets, by group
const GROUPS: [string, string[]][] = [
  ['layout', ['section', 'text', 'notice', 'empty']],
  ['lists', ['list', 'cards', 'stats']],
  ['actions', ['actions', 'form']],
]

type Props = {
  manifest: Manifest
  /** The whole graph, to draw the screens made in the logic by a trial. */
  graph: Graph
  /** The settings of the trials. */
  settings: Record<string, unknown>
  screens: Record<string, Screen>
  specs: WidgetSpec[]
  locale: string
  draft: string
  assets: string[]
  /** Surfaces whose screen is built in the logic (with « Rendre une page »). */
  inLogic: Set<string>
  /** Surfaces whose logic exists (an « À l'affichage d'une surface »). */
  logicFor: Set<string>
  /** Actions answered in the logic, as "surface.action". */
  handled: Set<string>
  /** The widget the check points at, by screen. */
  faulty?: { screen: string; widget: string }
  leftOpen: boolean
  rightOpen: boolean
  onChange: (screens: Record<string, Screen>) => void
  onLogic: (surface: string) => void
  onHandler: (surface: string, action: string) => void
  /** A screen made in the logic becomes drawn: its block cards turn into widgets. */
  onTakeOver: (surface: string) => void
  /** Opens the trial, where its settings are set. */
  onTry: () => void
  /** The manifest changed here: a screen's place, audience, names; a new screen. */
  onManifest: (m: Manifest) => void
  /** A screen taken out of the module: its layout with it. */
  onRemoveScreen: (surface: string) => void
  /** Told which screen is shown, when another is chosen. */
  onScreen?: (surface: string) => void
  assetUrl: (name: string) => string
}

export function Designer(p: Props) {
  const tw = t.server.studio.designer
  const lang = p.locale.startsWith('fr') ? 'fr' : 'en'
  const surfaces = (p.manifest.surfaces ?? []).map((s) => s.name)
  const [surface, setSurface] = useState(surfaces[0] ?? '')
  const [selected, setSelected] = useState<string | null>(null)
  const [drag, setDrag] = useState<Drag>(null)
  const [client, setClient] = useState<'web' | 'tv'>('web')
  const [viewLang, setViewLang] = useState(lang)
  // The screen filled with made-up values; those the author wrote are kept in this browser.
  const [withExamples, setWithExamples] = useState(true)
  const [own, setOwn] = useState<Record<string, Samples>>({})
  const current = surface || surfaces[0] || ''
  const screen = p.screens[current]
  const currentSurface = (p.manifest.surfaces ?? []).find((x) => x.name === current)
  const blocks = screen?.blocks ?? []
  const widget = selected ? find(blocks, selected) : undefined
  const spec = (kind: string) => p.specs.find((s) => s.kind === kind)

  const ownFor = (s: string) => own[s] ?? readOwnSamples(p.draft, s)
  // An example's words: the name of the property that shows each field (« Titre 1 »).
  const propLabel = (prop: string) => {
    for (const sp of p.specs) {
      const found = sp.props.find((x) => x.name === prop)
      if (found) return found.label[lang] ?? found.label.fr
    }
    return undefined
  }
  const samples = screen && withExamples ? makeSamples(screen, ownFor(current), propLabel) : null
  const setSample = (name: string, v: unknown) => {
    const next = { ...ownFor(current) }
    if (v === undefined || v === '') delete next[name]
    else next[name] = v
    setOwn({ ...own, [current]: next })
    writeOwnSamples(p.draft, current, next)
  }

  const setScreen = (s: Screen) => p.onChange({ ...p.screens, [current]: s })
  const setBlocks = (b: Widget[]) => setScreen({ ...(screen ?? { blocks: [] }), blocks: b })

  // A check that points at a block of this screen selects it.
  const faulty = p.faulty?.screen === current ? p.faulty.widget : undefined

  /** Adds a block where it can go: after the chosen one, inside it, or at the end of the screen. */
  const add = (kind: string, at?: Place) => {
    const w = makeWidget(p.specs, kind, blocks, p.locale, current)
    let place = at
    if (!place && selected) {
      const there = placeOf(blocks, selected)
      if (accepts(p.specs, blocks, selected).includes(kind)) place = { parent: selected, index: find(blocks, selected)?.children?.length ?? 0 }
      else if (there && accepts(p.specs, blocks, there.parent).includes(kind)) place = { parent: there.parent, index: there.index + 1 }
    }
    place ??= { parent: ROOT, index: blocks.length }
    setBlocks(insert(blocks, w, place))
    setSelected(w.id)
  }

  const onDrop = (at: Place) => {
    const d = drag
    setDrag(null)
    if (!d) return
    if (d.id) setBlocks(move(blocks, d.id, at))
    else add(d.kind, at)
  }

  // Delete removes the chosen block, Ctrl+D copies it, Alt+arrows move it.
  useEffect(() => {
    const keys = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (!selected || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.isContentEditable) return
      const w = find(blocks, selected)
      if (!w) return
      if (e.key === 'Delete' || e.key === 'Backspace') {
        e.preventDefault()
        setBlocks(remove(blocks, selected))
        setSelected(null)
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'd') {
        e.preventDefault()
        const at = placeOf(blocks, selected)!
        const c = cloneWidget(blocks, w)
        setBlocks(insert(blocks, c, { parent: at.parent, index: at.index + 1 }))
        setSelected(c.id)
      } else if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
        e.preventDefault()
        const at = placeOf(blocks, selected)!
        setBlocks(move(blocks, selected, { parent: at.parent, index: at.index + (e.key === 'ArrowUp' ? -1 : 2) }))
      } else if (e.key === 'Escape') setSelected(null)
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  })

  /** What a block may read: the screen's values, and each element repeated above it. */
  const scopeOf = (id: string): { scope: Param[]; lists: Param[] } => {
    const values = screen?.values ?? []
    const chain: Widget[] = []
    const walk = (ws: Widget[], path: Widget[]): boolean => {
      for (const w of ws) {
        if (w.id === id) {
          chain.push(...path)
          return true
        }
        if (walk(w.children ?? [], [...path, w])) return true
      }
      return false
    }
    walk(blocks, [])
    const scope = [...values]
    for (const a of chain) {
      if (!a.repeat) continue
      const list = scope.find((v) => v.name === a.repeat!.over)
      scope.push({ name: a.repeat.as, type: list?.type.startsWith('list<') ? list.type.slice(5, -1) : 'any' })
    }
    return { scope, lists: scope.filter((v) => v.type.startsWith('list<') || v.type === 'json' || v.type === 'any') }
  }

  const status = (s: string) => (p.screens[s] ? tw.drawn : p.inLogic.has(s) ? tw.inLogic : tw.notDrawn)

  const tree = (ws: Widget[], depth: number) =>
    ws.map((w) => {
      const Icon = ICONS[w.kind] ?? SquareStack
      return (
        <li key={w.id}>
          <button
            type="button"
            className={styles.node}
            data-selected={selected === w.id || undefined}
            data-faulty={faulty === w.id || undefined}
            /* i18n-ignore: CSS values */
            style={{ paddingLeft: 8 + depth * 14 }}
            onClick={() => setSelected(w.id)}
            draggable
            onDragStart={(e) => {
              e.dataTransfer.setData('application/x-protoflix-widget', w.id)
              setDrag({ kind: w.kind, id: w.id })
            }}
            onDragEnd={() => setDrag(null)}
          >
            <Icon size={13} aria-hidden="true" />
            <span>{spec(w.kind)?.label[lang] ?? w.kind}</span>
            {w.repeat && <span className={styles.nodeRepeat}>×</span>}
          </button>
          {!!w.children?.length && <ul>{tree(w.children, depth + 1)}</ul>}
        </li>
      )
    })

  return (
    <div className={styles.designer} data-left={p.leftOpen || undefined} data-right={p.rightOpen || undefined}>
      {p.leftOpen && (
        <aside className={styles.left}>
          <SplitPane
            name="screens"
            base={0.5}
            top={
              <>
              <section>
                <div className={styles.headRow}>
                  <h3>{tw.screens}</h3>
                  <button
                    type="button"
                    className={styles.addScreen}
                    onClick={() => {
                      const sf = newSurface(p.manifest)
                      p.onManifest({ ...p.manifest, surfaces: [...(p.manifest.surfaces ?? []), sf] })
                      setSurface(sf.name)
                      setSelected(null)
                      p.onScreen?.(sf.name)
                    }}
                  >
                    <Plus size={13} aria-hidden="true" />
                    {tw.newScreen}
                  </button>
                </div>
                {surfaces.length === 0 ? (
                  <p className={styles.help}>{tw.noSurface}</p>
                ) : (
                  <ul className={styles.screens}>
                    {surfaces.map((s) => (
                      <li key={s}>
                        <button
                          type="button"
                          data-selected={s === current || undefined}
                          onClick={() => {
                            setSurface(s)
                            setSelected(null)
                            p.onScreen?.(s)
                          }}
                        >
                          <PencilRuler size={14} aria-hidden="true" />
                          <span className={styles.screenName}>{(p.manifest.surfaces ?? []).find((x) => x.name === s)?.label?.[lang] ?? s}</span>
                          <span className={styles.screenState} data-state={p.screens[s] ? 'drawn' : p.inLogic.has(s) ? 'logic' : 'none'}>
                            {status(s)}
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
                {screen && (
                <section className={styles.treeBox}>
                  <h3>{tw.tree}</h3>
                  {blocks.length ? <ul className={styles.tree}>{tree(blocks, 0)}</ul> : <p className={styles.help}>{tw.treeEmpty}</p>}
                </section>
                )}
              </>
            }
            bottom={
              screen ? (
                <section>
                  <h3>{tw.palette}</h3>
                  <p className={styles.help}>{tw.paletteHelp}</p>
                  {GROUPS.map(([g, kinds]) => (
                    <div key={g} className={styles.group}>
                      <h4>{tw.groups[g]}</h4>
                      <div className={styles.tiles}>
                        {kinds.map((k) => {
                          const Icon = ICONS[k]
                          const s = spec(k)
                          if (!s) return null
                          return (
                            <button
                              key={k}
                              type="button"
                              className={styles.tile}
                              draggable
                              onDragStart={(e) => {
                                e.dataTransfer.setData('application/x-protoflix-widget-kind', k)
                                e.dataTransfer.effectAllowed = 'copy'
                                setDrag({ kind: k })
                              }}
                              onDragEnd={() => setDrag(null)}
                              onClick={() => add(k)}
                              aria-label={s.label[lang] ?? s.label.fr}
                              aria-description={s.help?.[lang]}
                              title={s.help?.[lang] ?? s.label[lang]}
                            >
                              <Icon size={18} aria-hidden="true" />
                              <span>{s.label[lang] ?? s.label.fr}</span>
                            </button>
                          )
                        })}
                      </div>
                    </div>
                  ))}
                </section>
              ) : undefined
            }
          />
        </aside>
      )}

      <div className={styles.center}>
        {screen || (current && p.inLogic.has(current)) ? (
          <>
            <div className={styles.viewBar}>
              <div className={styles.segmented} role="group" aria-label={tw.client}>
                {(['web', 'tv'] as const).map((c) => (
                  <button key={c} type="button" aria-pressed={client === c} onClick={() => setClient(c)}>
                    {tw.clients[c]}
                  </button>
                ))}
              </div>
              {screen && (
                <label className={styles.examples} title={tw.examplesHelp}>
                  <input type="checkbox" checked={withExamples} onChange={(e) => setWithExamples(e.target.checked)} />
                  <span>{tw.examples}</span>
                </label>
              )}
              <div className={styles.segmented} role="group" aria-label={tw.language}>
                {/* i18n-ignore: language codes */}
                {['fr', 'en'].map((l) => (
                  <button key={l} type="button" aria-pressed={viewLang === l} onClick={() => setViewLang(l)}>
                    {l.toUpperCase()}
                  </button>
                ))}
              </div>
            </div>
            {!screen ? (
              <LogicScreen
                key={current}
                draft={p.draft}
                manifest={p.manifest}
                graph={p.graph}
                settings={p.settings}
                surface={current}
                client={client}
                lang={viewLang}
                onLogic={() => p.onLogic(current)}
                onTakeOver={() => p.onTakeOver(current)}
                onTry={p.onTry}
              />
            ) : (
            <div className={styles.stage} aria-label={tw.device(tw.clients[client])} onClick={() => setSelected(null)} role="presentation">
              <DesignView
                placement={(p.manifest.surfaces ?? []).find((x) => x.name === current)?.placement}
                blocks={blocks}
                specs={p.specs}
                selected={selected}
                faulty={faulty}
                drag={drag}
                lang={viewLang}
                client={client}
                assetUrl={p.assetUrl}
                onSelect={setSelected}
                onDragStart={setDrag}
                onDragEnd={() => setDrag(null)}
                onDrop={onDrop}
                samples={samples}
              />
            </div>
            )}
          </>
        ) : current ? (
          <div className={styles.undrawn}>
            <PencilRuler size={28} aria-hidden="true" />
            <h3>{(p.manifest.surfaces ?? []).find((x) => x.name === current)?.label?.[lang] ?? current}</h3>
            <p>{p.inLogic.has(current) ? tw.inLogicHelp : tw.drawHelp}</p>
            <button
              type="button"
              className={styles.drawButton}
              onClick={() => {
                const section = makeWidget(p.specs, 'section', [], p.locale, current)
                p.onChange({ ...p.screens, [current]: { values: [], blocks: [section] } })
                setSelected(section.id)
              }}
            >
              {tw.draw}
            </button>
          </div>
        ) : (
          <div className={styles.undrawn}>
            <p>{tw.noSurface}</p>
          </div>
        )}
      </div>

      {p.rightOpen && (
        <aside className={styles.right}>
          {screen &&
            (widget && spec(widget.kind) ? (
              <WidgetDetails
                key={widget.id}
                widget={widget}
                spec={spec(widget.kind)!}
                {...scopeOf(widget.id)}
                lang={lang}
                assets={p.assets}
                surfaces={surfaces}
                handled={(a) => p.handled.has(`${current}.${a}`)}
                onHandler={(a) => p.onHandler(current, a)}
                onChange={(w) => setBlocks(update(blocks, widget.id, () => w))}
                onRemove={() => {
                  setBlocks(remove(blocks, widget.id))
                  setSelected(null)
                }}
                onDuplicate={() => {
                  const at = placeOf(blocks, widget.id)!
                  const c = cloneWidget(blocks, widget)
                  setBlocks(insert(blocks, c, { parent: at.parent, index: at.index + 1 }))
                  setSelected(c.id)
                }}
                onMove={(by) => {
                  const at = placeOf(blocks, widget.id)!
                  setBlocks(move(blocks, widget.id, { parent: at.parent, index: at.index + (by < 0 ? -1 : 2) }))
                }}
              />
            ) : (
              <ScreenSettings
                screen={screen}
                lang={lang}
                onChange={setScreen}
                logicExists={p.logicFor.has(current)}
                onLogic={() => p.onLogic(current)}
                samples={withExamples ? samples : null}
                own={ownFor(current)}
                onSample={setSample}
              />
            ))}
          {!screen && <p className={styles.help}>{current ? tw.builtInLogic : tw.nothingSelected}</p>}
          {!widget && currentSurface && (
            <SurfaceForm
              key={current}
              surface={currentSurface}
              onChange={(change) => p.onManifest({ ...p.manifest, surfaces: (p.manifest.surfaces ?? []).map((x) => (x.name === current ? { ...x, ...change } : x)) })}
              onRemove={() => {
                p.onRemoveScreen(current)
                setSurface('')
                setSelected(null)
              }}
            />
          )}
        </aside>
      )}
    </div>
  )
}
