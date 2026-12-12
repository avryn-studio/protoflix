import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { t, useLocale } from '../../../i18n'
import { errorText } from '../../../api/errors'
import { useResource } from '../../../api/store'
import { adminModulesResource } from '../../../api/resources/admin'
import { ChevronLeft, Ellipsis, PencilRuler, Play, Workflow, Expand, PanelLeftClose, PanelLeftOpen, PanelRightClose, PanelRightOpen, Redo2, Shrink, Undo2, WandSparkles, SlidersHorizontal } from 'lucide-react'
import { Button } from '../../../design/primitives/Button'
import { IconButton } from '../../../design/primitives/IconButton'
import { OfferCapabilities } from '../OfferCapabilities'
import { addedLabel } from '../offerWords'
import { Segmented } from '../../../design/primitives/Segmented'
import { Dialog } from '../../../design/primitives/Dialog'
import { useModuleStore } from '../../../lib/moduleStore'
import type { ModuleOffer } from '../../../lib/moduleStore'
import { PageHeader } from '../ui'
import { SplitPane } from './SplitPane'
import { pinLabel, shapesOf, typeLabel } from './pins'
import { arrange, arrangeByEvent } from './layout'
import { extractFunction } from './extract'
import type { Lead, PendingLink } from './Canvas'
import { useCardDocs } from './families'
import { copiedCard, copyCard } from './clipboard'
import { Inspector } from './Inspector'
import { Palette, Structure } from './Palette'
import { studioApi } from './api'
import type { Check, Manifest } from './api'
import { withCapabilities } from './capabilities'
import { ModuleSummary } from './ModuleSummary'
import { KINDS, withEngineFormat, withScreens } from './screens/tree'
import { takeOver } from './screens/fromLogic'
import { CheckPill, MenuButton, SaveState } from './Toolbar'
import { problemsOf } from './problems'
import { explain } from './explain'
import type { Problem } from './problems'
import {
  addNode,
  assignable,
  newId,
  connect,
  emptyGraph,
  history,
  moveNode,
  pinOf,
  push,
  redo,
  removeNodes,
  duplicateMany,
  label,
  scopeOf,
  staticInfo,
  undo,
  updateNode,
  withScope,
} from './model'
import type { Card, Graph, GraphNode, History, NodeInfo, Scope, Screen, WidgetSpec } from './model'
import type { TrialStep } from './TrialDrawer'
import styles from './Studio.module.css'

// Each its own chunk, fetched when shown: the studio's chunk stays within the page budget.
const Canvas = lazy(() => import('./Canvas').then((m) => ({ default: m.Canvas })))
const ModuleForm = lazy(() => import('./ModuleForm').then((m) => ({ default: m.ModuleForm })))
const Drafts = lazy(() => import('./Drafts').then((m) => ({ default: m.Drafts })))
const Designer = lazy(() => import('./screens/Designer').then((m) => ({ default: m.Designer })))
const TrialDrawer = lazy(() => import('./TrialDrawer').then((m) => ({ default: m.TrialDrawer })))
const SubmitDialog = lazy(() => import('./SubmitDialog').then((m) => ({ default: m.SubmitDialog })))


type Doc = { manifest: Manifest; graph: Graph }

/** The panels around the canvas: their width, and whether they are open, kept between visits. */
type Layout = { left: number; right: number; leftOpen: boolean; rightOpen: boolean; trial: number; trialOpen: boolean }
// i18n-ignore: a storage key
const LAYOUT_KEY = 'protoflix.studio.layout'
const SIDES = { left: { min: 200, max: 420, base: 240 }, right: { min: 300, max: 620, base: 380 }, trial: { min: 180, max: 720, base: 320 } }
const readLayout = (): Layout => {
  const base: Layout = { left: SIDES.left.base, right: SIDES.right.base, leftOpen: true, rightOpen: true, trial: SIDES.trial.base, trialOpen: false }
  try {
    const v = JSON.parse(localStorage.getItem(LAYOUT_KEY) ?? '{}') as Partial<Layout>
    const within = (n: unknown, s: { min: number; max: number; base: number }) => (typeof n === 'number' && n >= s.min && n <= s.max ? n : s.base)
    return {
      left: within(v.left, SIDES.left),
      right: within(v.right, SIDES.right),
      leftOpen: v.leftOpen !== false,
      rightOpen: v.rightOpen !== false,
      trial: within(v.trial, SIDES.trial),
      trialOpen: v.trialOpen === true,
    }
  } catch {
    return base
  }
}

// i18n-ignore: a storage key
const TRIAL_KEY = 'protoflix.studio.trial'
/** The settings of a draft's trials, kept in this browser (never its secrets). */
const readTrial = (draft: string): Record<string, unknown> => {
  try {
    return (JSON.parse(localStorage.getItem(TRIAL_KEY) ?? '{}') as Record<string, Record<string, unknown>>)[draft] ?? {}
  } catch {
    return {}
  }
}
const writeTrial = (draft: string, s: Record<string, unknown>) => {
  try {
    const all = JSON.parse(localStorage.getItem(TRIAL_KEY) ?? '{}') as Record<string, Record<string, unknown>>
    all[draft] = s
    localStorage.setItem(TRIAL_KEY, JSON.stringify(all))
  } catch {
    // A full or forbidden storage only loses the trial's settings.
  }
}

/** The handle beside a panel: dragged, or moved with the arrows; a double-click gives back its first width. */
function PanelHandle({ side, width, onWidth }: { side: 'left' | 'right'; width: number; onWidth: (w: number) => void }) {
  const start = useRef<{ x: number; w: number } | null>(null)
  const s = SIDES[side]
  const set = (w: number) => onWidth(Math.round(Math.min(s.max, Math.max(s.min, w))))
  const dir = side === 'left' ? 1 : -1
  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={side === 'left' ? t.server.studio.panel.resizeLeft : t.server.studio.panel.resize}
      aria-valuemin={s.min}
      aria-valuemax={s.max}
      aria-valuenow={width}
      tabIndex={0}
      className={styles.handle}
      onPointerDown={(e) => {
        start.current = { x: e.clientX, w: width }
        e.currentTarget.setPointerCapture(e.pointerId)
      }}
      onPointerMove={(e) => start.current && set(start.current.w + dir * (e.clientX - start.current.x))}
      onPointerUp={() => (start.current = null)}
      onDoubleClick={() => set(s.base)}
      onKeyDown={(e) => {
        if (e.key === 'ArrowLeft') set(width - dir * 24)
        else if (e.key === 'ArrowRight') set(width + dir * 24)
        else return
        e.preventDefault()
      }}
    />
  )
}

/** The Module mode: its sections on the left, followed as the page scrolls; the form beside. */
function ModulePage({ children }: { children: ReactNode }) {
  const ts = t.server.studio
  const body = useRef<HTMLDivElement>(null)
  const [active, setActive] = useState(0)
  const titles = [ts.module.identity, ts.module.settings, ts.images.title, ts.module.capabilities, ts.module.adminView]
  // i18n-ignore: a selector
  const heads = () => [...(body.current?.querySelectorAll('legend, h3') ?? [])].filter((el) => titles.includes(el.textContent?.trim() ?? ''))
  return (
    <div className={styles.modulePage}>
      <nav className={styles.moduleNav} aria-label={ts.panel.contents}>
        {titles.map((title, i) => (
          <button
            key={title}
            type="button"
            aria-current={active === i || undefined}
            onClick={() => {
              setActive(i)
              heads()
                .find((el) => el.textContent?.trim() === title)
                ?.scrollIntoView({ behavior: 'smooth', block: 'start' })
            }}
          >
            {title}
          </button>
        ))}
        <p className={styles.moduleNote}>{ts.module.screensElsewhere}</p>
      </nav>
      <div
        className={styles.moduleBody}
        ref={body}
        onScroll={(e) => {
          // The section whose title passed the top last is the one being read.
          const top = e.currentTarget.getBoundingClientRect().top + 24
          let i = 0
          heads().forEach((el) => {
            const k = titles.indexOf(el.textContent?.trim() ?? '')
            if (el.getBoundingClientRect().top <= top && k >= 0) i = k
          })
          setActive(i)
        }}
      >
        <div className={styles.moduleColumn}>{children}</div>
      </div>
    </div>
  )
}

/** A card that draws (a block, a page, a form): its part is the Screens mode's. */
// i18n-ignore: card kinds
const isVisual = (kind: string) => kind.startsWith('ui.') || kind === 'return.page' || kind === 'return.form'

/** The actions a screen's buttons and forms invoke. */
function invokesOf(ws: { props?: Record<string, unknown>; children?: unknown[] }[]): string[] {
  const out: string[] = []
  for (const w of ws) {
    for (const v of Object.values(w.props ?? {})) {
      const inv = v && typeof v === 'object' ? (v as { invoke?: unknown }).invoke : undefined
      if (typeof inv === 'string') out.push(inv)
    }
    out.push(...invokesOf((w.children ?? []) as typeof ws))
  }
  return out
}

/** The first place of a grid where no card stands: new cards never hide others. */
function freeSpot(nodes: { at?: [number, number] }[]): [number, number] {
  const taken = (x: number, y: number) => nodes.some((n) => Math.abs((n.at?.[0] ?? 0) - x) < 260 && Math.abs((n.at?.[1] ?? 0) - y) < 180)
  for (let i = 0; ; i++) {
    const x = 40 + (i % 5) * 280
    const y = 40 + Math.floor(i / 5) * 200
    if (!taken(x, y)) return [x, y]
  }
}

/** /admin/modules?vue=studio: modules made without code (ADR 0038). */
export function StudioPage() {
  const [params, setParams] = useSearchParams()
  const id = params.get('brouillon')
  // A draft started from an example opens tidied: its cards were placed before they took their titles' width.
  const tidy = params.get('ranger') === '1'
  return id ? (
    <Editor key={id} id={id} tidy={tidy} onTidied={() => setParams({ vue: 'studio', brouillon: id }, { replace: true })} onClose={() => setParams({ vue: 'studio' }, { replace: true })} />
  ) : (
    <Suspense fallback={null}>
      <Drafts onOpen={(d, fromExample) => setParams(fromExample ? { vue: 'studio', brouillon: d, ranger: '1' } : { vue: 'studio', brouillon: d })} />
    </Suspense>
  )
}

const isTyping = (e: KeyboardEvent) => {
  const el = e.target as HTMLElement | null
  return !!el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || el.isContentEditable)
}

function Editor({ id, tidy: tidyOnOpen, onTidied, onClose }: { id: string; tidy?: boolean; onTidied?: () => void; onClose: () => void }) {
  const ts = t.server.studio
  const locale = useLocale()
  const store = useModuleStore()
  const [cards, setCards] = useState<Card[]>([])
  const [widgets, setWidgets] = useState<WidgetSpec[]>([])
  // Screens (the designer) or Logic (the graph), as Unreal's widget blueprints.
  const [mode, setMode] = useState<'screens' | 'logic' | 'module'>('logic')
  const [doc, setDoc] = useState<History<Doc> | null>(null)
  const [error, setError] = useState('')
  const [check, setCheck] = useState<Check | null>(null)
  const [fn, setFn] = useState('')
  const [selected, setSelected] = useState<string | null>(null)
  const [pending, setPending] = useState<PendingLink | null>(null)
  // The right panel of the logic: the chosen card, or the module at a glance.
  const [, setTab] = useState<'card'>('card')
  const [step, setStep] = useState<TrialStep | null>(null)
  const [stops, setStops] = useState<Set<string>>(new Set())
  const [saved, setSaved] = useState<'saved' | 'dirty' | 'saving' | 'error'>('saved')
  const [savedAt, setSavedAt] = useState<Date | null>(null)
  // « Essayer » opens the trial drawer and runs it at once (force).
  const [force, setForce] = useState(0)
  // The screen the designer shows: the trial offers its own.
  const [designSurface, setDesignSurface] = useState<string | undefined>(undefined)
  // The card the canvas brings into view, each time it is asked (round).
  const [focus, setFocus] = useState<{ id: string; round: number } | null>(null)
  const [arranged, setArranged] = useState(0)
  const [canPaste, setCanPaste] = useState(() => copiedCard() !== null)
  const [layout, setLayoutState] = useState(readLayout)
  const setLayout = (change: Partial<Layout>) =>
    setLayoutState((l) => {
      const next = { ...l, ...change }
      localStorage.setItem(LAYOUT_KEY, JSON.stringify(next))
      return next
    })
  const focused = !layout.leftOpen && !layout.rightOpen
  // [ and ] fold or open a panel, Ctrl+\ leaves the canvas alone (or brings both back).
  useEffect(() => {
    const keys = (e: KeyboardEvent) => {
      if (isTyping(e) || e.altKey) return
      if ((e.ctrlKey || e.metaKey) && e.key === '\\') {
        e.preventDefault()
        setLayoutState((l) => {
          const alone = !l.leftOpen && !l.rightOpen
          const next = { ...l, leftOpen: alone, rightOpen: alone }
          localStorage.setItem(LAYOUT_KEY, JSON.stringify(next))
          return next
        })
      } else if (!e.ctrlKey && !e.metaKey && (e.key === '[' || e.key === ']')) {
        e.preventDefault()
        const k = e.key === '[' ? 'leftOpen' : 'rightOpen'
        setLayoutState((l) => {
          const next = { ...l, [k]: !l[k] }
          localStorage.setItem(LAYOUT_KEY, JSON.stringify(next))
          return next
        })
      }
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  }, [])
  const docs = useCardDocs(locale)
  const [offer, setOffer] = useState<ModuleOffer | null>(null)
  const [confirmed, setConfirmed] = useState(false)
  const [installing, setInstalling] = useState(false)
  const [installed, setInstalled] = useState(false)
  const modules = useResource(adminModulesResource).data
  const state = modules?.find((m) => m.id === id)?.state
  const [notice, setNotice] = useState('')
  // What was just done, said once: a screen taken over by the designer.
  const [info, setInfo] = useState('')
  const first = useRef(true)
  // Images changed: the check reads them again.
  const [assetsRound, setAssetsRound] = useState(0)
  const [trialSettings, setTrialSettings] = useState<Record<string, unknown>>(() => readTrial(id))
  const [assets, setAssets] = useState<string[]>([])
  useEffect(() => {
    studioApi
      .assets(id)
      .then((r) => setAssets(r.assets.map((a) => a.name)))
      .catch(() => {})
  }, [id, assetsRound])
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    Promise.all([studioApi.cards(), studioApi.draft(id)])
      .then(([c, d]) => {
        setCards(c.cards)
        setWidgets(c.widgets ?? [])
        let graph: Graph = { ...emptyGraph(), ...d.graph }
        if (tidyOnOpen) {
          const kinds = Object.fromEntries(c.cards.map((x) => [x.kind, x]))
          const tidyScope = (sc: Scope) => {
            const infos = Object.fromEntries(sc.nodes.map((n) => [n.id, staticInfo(kinds[n.card])]))
            const places = arrange(sc, shapesOf(sc, infos, kinds, locale))
            return { ...sc, nodes: sc.nodes.map((n) => (places[n.id] ? { ...n, at: places[n.id] } : n)) }
          }
          graph = withScope(graph, '', tidyScope)
          for (const f of graph.functions ?? []) graph = withScope(graph, f.name, tidyScope)
          // Kept at once, like any change.
          first.current = false
          onTidied?.()
        }
        setDoc(history({ manifest: d.manifest, graph }))
        // A module with screens opens on them, as Unreal's widget blueprints open on their designer.
        if (d.manifest.surfaces?.length) setMode('screens')
      })
      .catch((e) => setError(errorText(e, 'modules')))
    // Once per draft: tidying and the language are read at opening only.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id])

  const byKind = useMemo(() => Object.fromEntries(cards.map((c) => [c.kind, c])), [cards])
  const present = doc?.present

  // The server checks each version, a moment after the last change.
  useEffect(() => {
    if (!present) return
    const ctl = new AbortController()
    const timer = setTimeout(() => {
      studioApi
        .check(present.manifest, present.graph, id, ctl.signal)
        .then((c) => {
          setCheck(c)
          // The capabilities follow the graph, without an entry in the history.
          const m = withCapabilities(present.manifest, c)
          if (m !== present.manifest) setDoc((h) => (h ? { ...h, present: { ...h.present, manifest: m } } : h))
        })
        .catch(() => {})
    }, 350)
    return () => {
      clearTimeout(timer)
      ctl.abort()
    }
  }, [present, id, assetsRound])

  // Kept on the server a little after each change.
  useEffect(() => {
    if (!present) return
    if (first.current) {
      first.current = false
      return
    }
    setSaved('dirty')
    const timer = setTimeout(() => {
      setSaved('saving')
      studioApi
        .save(id, present.manifest, present.graph)
        .then(() => {
          setSaved('saved')
          setSavedAt(new Date())
        })
        .catch(() => setSaved('error'))
    }, 1200)
    return () => clearTimeout(timer)
  }, [present, id])

  // Every change keeps the format right: 2 once a screen is drawn or a wire has points.
  const edit = useCallback(
    (change: (d: Doc) => Doc) =>
      setDoc((h) => {
        if (!h) return h
        const d = change(h.present)
        const graph = withScreens(d.graph, d.graph.screens ?? {})
        return push(h, { graph, manifest: withEngineFormat(d.manifest, graph) })
      }),
    [],
  )
  const editScope = (change: Parameters<typeof withScope>[2]) => edit((d) => ({ ...d, graph: withScope(d.graph, fn, change) }))

  useEffect(() => {
    const keys = (e: KeyboardEvent) => {
      if (isTyping(e) || !(e.ctrlKey || e.metaKey)) return
      if (e.key === 'z' && !e.shiftKey) {
        e.preventDefault()
        setDoc((h) => (h ? undo(h) : h))
      } else if (e.key === 'y' || (e.key === 'Z' && e.shiftKey) || (e.key === 'z' && e.shiftKey)) {
        e.preventDefault()
        setDoc((h) => (h ? redo(h) : h))
      }
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  }, [])

  if (error) {
    return (
      <div className={styles.page}>
        <PageHeader title={ts.title} />
        <p className={styles.problem} role="alert">
          {error}
        </p>
        <Button variant="secondary" onClick={onClose}>
          {ts.drafts.back}
        </Button>
      </div>
    )
  }
  if (!doc || !present) return <p className={styles.help}>{ts.loading}</p>

  const scope = scopeOf(present.graph, fn)
  const infos: Record<string, NodeInfo> = {}
  for (const n of scope.nodes) infos[n.id] = check?.nodes[fn]?.[n.id] ?? staticInfo(byKind[n.card])
  const node = selected ? scope.nodes.find((n) => n.id === selected) : undefined

  // The values of the trial step shown, on the inputs its outputs lead to.
  const values: Record<string, string> = {}
  if (step?.outputs && (step.function ?? '') === fn) {
    for (const l of scope.links) {
      const from = pinOf(l.from)
      if (from.node === step.node && from.pin in step.outputs) {
        const v = step.outputs[from.pin]
        values[l.to] = typeof v === 'string' ? v : JSON.stringify(v)
      }
    }
  }

  // What the cards' settings may name, in words.
  const lang = locale.startsWith('fr') ? 'fr' : 'en'
  const refs = {
    surfaces: (present.manifest.surfaces ?? []).map((s) => ({ value: s.name, label: `${s.label?.[lang] || s.name} · ${ts.module.placements[s.placement as keyof typeof ts.module.placements] ?? s.placement}` })),
    settings: (present.manifest.settings ?? []).map((s) => ({ value: s.key, label: s.label || s.key })),
    variables: (present.graph.variables ?? []).map((v) => ({ value: v.name, label: `${v.name} · ${typeLabel(v.type)}` })),
    functions: (present.graph.functions ?? []).map((f) => ({ value: f.name, label: f.name })),
    // The actions the screens invoke, and those already answered.
    actions: [
      ...new Set([
        ...Object.values(present.graph.screens ?? {}).flatMap((sc) => invokesOf(sc.blocks)),
        ...present.graph.nodes.filter((n) => n.card === KINDS.action).map((n) => String(n.config?.action ?? '')),
        ...[present.graph, ...(present.graph.functions ?? [])].flatMap((u) => u.nodes.filter((n) => n.card === 'ui.action_invoke').map((n) => String(n.config?.action ?? ''))), // i18n-ignore: a card kind
      ]),
    ].filter(Boolean),
  }

  // What shows is drawn in Screens: the logic gives values. Its block cards and
  // « Rendre une page » are no longer offered; the screens still built with them
  // are offered to be taken over, all at once.
  const logicCards = cards.filter((c) => !isVisual(c.kind))
  const inLogic = [...new Set(present.graph.nodes.filter((n) => n.card === KINDS.render && !present.graph.screens?.[String(n.config?.surface)]).map((n) => String(n.config?.surface)))]
  const takeOverAll = () => {
    const typeOf = (node: string, pin: string) => check?.nodes['']?.[node]?.outputs.find((o) => o.name === pin)?.type
    let graph = present.graph
    let done = 0
    for (const sf of inLogic) {
      const r = takeOver(graph, sf, widgets, typeOf)
      if ('why' in r) continue
      graph = r.graph
      done++
    }
    if (!done) {
      setNotice(ts.designer.takeOverFailed)
      return
    }
    const g = withScreens(graph, graph.screens ?? {})
    edit((d) => ({ graph: g, manifest: withEngineFormat(d.manifest, g) }))
    setInfo(ts.designer.tookOverAll(done))
    setTimeout(() => setInfo(''), 9000)
  }

  /** A starting point in words: the screen and what happens to it. */
  const eventName = (n: GraphNode) => {
    const sf = present.manifest.surfaces?.find((x) => x.name === n.config?.surface)
    const name = sf ? sf.label?.[locale.startsWith('fr') ? 'fr' : 'en'] || sf.name : ''
    // i18n-ignore: card kinds
    if (n.card === 'event.surface_render') return ts.trial.shown(name)
    // i18n-ignore: a card kind
    if (n.card === 'event.surface_action') return ts.trial.acted(name, String(n.config?.action ?? ''))
    return label(byKind[n.card]?.label, locale) || n.card
  }

  /** The logic of a screen: its « À l'affichage d'une surface », made with « Donner les valeurs de l'écran » if missing. */
  const openLogic = (surface: string) => {
    const main = scopeOf(present.graph, '')
    const ev = main.nodes.find((n) => n.card === KINDS.render && n.config?.surface === surface)
    setMode('logic')
    setFn('')
    if (ev) {
      const give = main.nodes.find((n) => n.card === KINDS.give && n.config?.surface === surface)
      const retCard = byKind[KINDS.give]
      if (give || !retCard || !present.graph.screens?.[surface]) {
        setSelected((give ?? ev).id)
        setFocus((f) => ({ id: (give ?? ev).id, round: (f?.round ?? 0) + 1 }))
        return
      }
      // Its logic ends another way (« Rendre une page »): the card that gives the values, beside, to link in its place.
      const r = addNode(main, retCard, freeSpot(main.nodes))
      r.scope.nodes = r.scope.nodes.map((n) => (n.id === r.id ? { ...n, config: { surface } } : n))
      edit((d) => ({ ...d, graph: withScope(d.graph, '', () => r.scope) }))
      setSelected(r.id)
      setTab('card')
      setFocus((f) => ({ id: r.id, round: (f?.round ?? 0) + 1 }))
      return
    }
    const evCard = byKind[KINDS.render]
    const retCard = byKind[KINDS.give]
    if (!evCard || !retCard) return
    const at = freeSpot(main.nodes)
    const a = addNode(main, evCard, at)
    a.scope.nodes = a.scope.nodes.map((n) => (n.id === a.id ? { ...n, config: { surface } } : n))
    const b = addNode(a.scope, retCard, [at[0] + 300, at[1]])
    b.scope.nodes = b.scope.nodes.map((n) => (n.id === b.id ? { ...n, config: { surface } } : n))
    const linked = connect(b.scope, `${a.id}.then`, `${b.id}.exec`, true)
    edit((d) => ({ ...d, graph: withScope(d.graph, '', () => linked) }))
    setSelected(b.id)
    setTab('card')
    setFocus((f) => ({ id: b.id, round: (f?.round ?? 0) + 1 }))
  }
  /** The starting point of an action a screen invokes, with « Relire la surface » to begin with. */
  const addHandler = (surface: string, action: string) => {
    const main = scopeOf(present.graph, '')
    const evCard = byKind[KINDS.action]
    const retCard = byKind[KINDS.refresh]
    if (!evCard || !retCard) return
    const at = freeSpot(main.nodes)
    const a = addNode(main, evCard, at)
    a.scope.nodes = a.scope.nodes.map((n) => (n.id === a.id ? { ...n, config: { surface, action } } : n))
    const b = addNode(a.scope, retCard, [at[0] + 300, at[1]])
    const linked = connect(b.scope, `${a.id}.then`, `${b.id}.exec`, true)
    edit((d) => ({ ...d, graph: withScope(d.graph, '', () => linked) }))
    setMode('logic')
    setFn('')
    setSelected(a.id)
    setFocus((f) => ({ id: a.id, round: (f?.round ?? 0) + 1 }))
  }

  /** A card placed at a point, linked to the wire it was picked for (from an output, or into an input). */
  const addAt = (c: Card, at: [number, number], lead?: Lead) => {
    const info = staticInfo(c)
    const place: [number, number] = lead?.dir === 'in' ? [at[0] - 240, at[1]] : at
    const r = addNode(scope, c, place)
    let next = r.scope
    if (lead?.dir === 'out') {
      const pin = lead.exec ? (info.exec ? 'exec' : '') : (info.inputs.find((x) => assignable(lead.type, x.type))?.name ?? '')
      if (pin) next = connect(next, lead.ref, `${r.id}.${pin}`, lead.exec)
    } else if (lead?.dir === 'in') {
      const pin = lead.exec ? (info.exec_outputs[0] ?? '') : (info.outputs.find((x) => assignable(x.type, lead.type))?.name ?? '')
      if (pin) next = connect(next, `${r.id}.${pin}`, lead.ref, lead.exec)
    }
    editScope(() => next)
    setSelected(r.id)
    setPending(null)
    setTab('card')
  }
  /** A copy of a card beside it (or where asked), with its settings and values, without its links. */
  const copyOf = (n: GraphNode, at: [number, number]) => {
    const id = newId(scope, n.card)
    editScope((sc) => ({ ...sc, nodes: [...sc.nodes, { ...n, id, at }] }))
    setSelected(id)
  }
  const duplicate = (id: string) => {
    const n = scope.nodes.find((x) => x.id === id)
    if (n) copyOf(n, [(n.at?.[0] ?? 0) + 32, (n.at?.[1] ?? 0) + 32])
  }
  const copy = (id: string) => {
    const n = scope.nodes.find((x) => x.id === id)
    if (!n) return
    copyCard(n)
    setCanPaste(true)
  }
  const paste = (at?: [number, number]) => {
    const c = copiedCard()
    if (!c) return
    copyOf(c, at ?? [(c.at?.[0] ?? 0) + 48, (c.at?.[1] ?? 0) + 48])
  }

  const add = (c: Card) => {
    const at = freeSpot(scope.nodes)
    const r = addNode(scope, c, at)
    editScope(() => r.scope)
    setSelected(r.id)
    setTab('card')
  }

  const namer = (f: string) => ({
    card: (nid: string) => {
      const x = scopeOf(present.graph, f).nodes.find((m) => m.id === nid)
      return (x && label(byKind[x.card]?.label, locale)) || nid
    },
    kind: (k: string) => label(byKind[k]?.label, locale) || k,
  })
  const problems = problemsOf(check, namer, present.manifest)
  const blocked = problems.length > 0
  const go = (pr: Problem) => {
    if (pr.screen) {
      setMode('screens')
      return
    }
    if (pr.tab) {
      setMode('module')
      // The form is drawn first; then its field, in view and ready to type in.
      if (pr.field) requestAnimationFrame(() => requestAnimationFrame(() => document.getElementById(pr.field!)?.focus()))
      return
    }
    if (!pr.node) return
    setMode('logic')
    setFn(pr.function ?? '')
    setSelected(pr.node)
    setTab('card')
    setFocus((f) => ({ id: pr.node!, round: (f?.round ?? 0) + 1 }))
  }
  // Tidying: the cards glide to their places in the order things happen.
  // With several starting points, each gets its band and its frame, named.
  const tidy = () => {
    const shapes = shapesOf(scope, infos, byKind, locale)
    const events = scope.nodes.filter((n) => shapes[n.id]?.role === 'event')
    if (events.length < 2) {
      const places = arrange(scope, shapes)
      editScope((sc) => ({ ...sc, nodes: sc.nodes.map((n) => (places[n.id] ? { ...n, at: places[n.id] } : n)) }))
    } else {
      const { places, frames } = arrangeByEvent(scope, shapes, eventName)
      // The frames of an earlier tidying go; those the author drew stay.
      const named = new Set(events.map(eventName))
      editScope((sc) => ({
        ...sc,
        nodes: sc.nodes.map((n) => (places[n.id] ? { ...n, at: places[n.id] } : n)),
        comments: [...(sc.comments ?? []).filter((c) => !named.has(c.text)), ...frames],
      }))
    }
    setArranged((r) => r + 1)
  }
  const install = async () => {
    setInstalling(true)
    setNotice('')
    try {
      await studioApi.save(id, present.manifest, present.graph)
      setConfirmed(false)
      setOffer(await studioApi.stage(id))
    } catch (e) {
      setNotice(errorText(e, 'modules'))
    } finally {
      setInstalling(false)
    }
  }

  return (
    <div className={styles.editor}>
      <header className={styles.toolbar}>
        <Button variant="ghost" size="sm" onClick={onClose}>
          <ChevronLeft size={16} aria-hidden="true" />
          {ts.drafts.back}
        </Button>
        <div className={styles.heading}>
          <h1 className={styles.editorTitle}>{present.manifest.name || id}</h1>
          {/* Three views of one module: a radio group, one Tab stop, the arrows to move. */}
          <Segmented
            label={ts.designer.modesLabel}
            value={mode}
            onChange={setMode}
            options={[
              { id: 'screens', label: ts.designer.modes.screens, icon: <PencilRuler size={14} aria-hidden="true" /> },
              { id: 'logic', label: ts.designer.modes.logic, icon: <Workflow size={14} aria-hidden="true" /> },
              { id: 'module', label: ts.designer.modes.module, icon: <SlidersHorizontal size={14} aria-hidden="true" /> },
            ]}
          />
          <CheckPill
            check={check}
            problems={problems}
            onGo={go}
            nameOf={(pr) => {
              const n = scopeOf(present.graph, pr.function ?? '').nodes.find((x) => x.id === pr.node)
              return (n && label(byKind[n.card]?.label, locale)) || pr.node || ''
            }}
          />
          <SaveState state={saved} at={savedAt} locale={locale} />
        </div>
        <div className={styles.tools}>
          {/* i18n-ignore: the tooltip's side */}
          <IconButton label={layout.leftOpen ? ts.panel.hideLeft : ts.panel.showLeft} size="sm" tooltip="bottom" className={styles.tool} aria-pressed={layout.leftOpen} onClick={() => setLayout({ leftOpen: !layout.leftOpen })}>
            {layout.leftOpen ? <PanelLeftClose size={16} aria-hidden="true" /> : <PanelLeftOpen size={16} aria-hidden="true" />}
          </IconButton>
          {/* i18n-ignore: the tooltip's side */}
          <IconButton label={focused ? ts.panel.unfocus : ts.panel.focus} size="sm" tooltip="bottom" className={styles.tool} aria-pressed={focused} onClick={() => setLayout({ leftOpen: focused, rightOpen: focused })}>
            {focused ? <Shrink size={16} aria-hidden="true" /> : <Expand size={16} aria-hidden="true" />}
          </IconButton>
          {/* i18n-ignore: the tooltip's side */}
          <IconButton label={layout.rightOpen ? ts.panel.hideRight : ts.panel.showRight} size="sm" tooltip="bottom" className={styles.tool} aria-pressed={layout.rightOpen} onClick={() => setLayout({ rightOpen: !layout.rightOpen })}>
            {layout.rightOpen ? <PanelRightClose size={16} aria-hidden="true" /> : <PanelRightOpen size={16} aria-hidden="true" />}
          </IconButton>
          <span className={styles.toolSep} aria-hidden="true" />
          {/* i18n-ignore: the tooltip's side */}
          <IconButton label={ts.undoKey} size="sm" tooltip="bottom" className={styles.tool} onClick={() => setDoc(undo(doc))} disabled={!doc.past.length} aria-keyshortcuts="Control+Z">
            <Undo2 size={16} aria-hidden="true" />
          </IconButton>
          {/* i18n-ignore: the tooltip's side */}
          <IconButton label={ts.redoKey} size="sm" tooltip="bottom" className={styles.tool} onClick={() => setDoc(redo(doc))} disabled={!doc.future.length} aria-keyshortcuts="Control+Shift+Z">
            <Redo2 size={16} aria-hidden="true" />
          </IconButton>
          {/* i18n-ignore: the tooltip's side */}
          <IconButton label={ts.tidy} size="sm" tooltip="bottom" className={styles.tool} onClick={tidy} disabled={!scope.nodes.length}>
            <WandSparkles size={16} aria-hidden="true" />
          </IconButton>
        </div>
        <MenuButton
          label={ts.more}
          iconOnly
          icon={<Ellipsis size={16} aria-hidden="true" />}
          items={[
            { label: ts.submit.button, hint: ts.submitHint, disabled: blocked, onSelect: () => setSubmitting(true) },
            { label: ts.export, hint: ts.exportHint, href: studioApi.packageUrl(id), download: true },
          ]}
        />
        <Button
          variant="secondary"
          size="sm"
          aria-pressed={layout.trialOpen}
          onClick={() => {
            setLayout({ trialOpen: true })
            setForce((n) => n + 1)
          }}
          disabled={blocked}
          title={blocked ? ts.state.fixFirst : undefined}
        >
          <Play size={14} aria-hidden="true" />
          {ts.tryButton}
        </Button>
        <Button variant="contrast" size="sm" onClick={install} busy={installing} disabled={blocked} title={blocked ? ts.state.fixFirst : undefined}>
          {ts.install}
        </Button>
      </header>
      {installed && state && (
        <p className={styles.okNote} role="status">
          {state === 'disabled' ? ts.installed : state === 'enabled' ? ts.installedActive : ts.installedWaits}
          {state === 'enabled' ? (
            present.manifest.surfaces?.some((s) => s.placement === 'home') && <Link to="/">{ts.seeHome}</Link>
          ) : (
            <Link to={`/admin/modules?module=${encodeURIComponent(id)}`}>{state === 'disabled' ? ts.activate : ts.openInModules}</Link>
          )}
        </p>
      )}
      {inLogic.length > 0 && (
        <div className={styles.visualNote} role="note">
          <span>{ts.designer.visualInLogic(inLogic.length)}</span>
          <Button variant="contrast" size="sm" onClick={takeOverAll}>
            {ts.designer.takeOverAll}
          </Button>
        </div>
      )}
      {info && (
        <p className={styles.okNote} role="status">
          {info}
        </p>
      )}
      {notice && (
        <p className={styles.problem} role="alert">
          {notice}
        </p>
      )}

      {mode === 'screens' && (
        <Suspense fallback={null}>
          <Designer
            manifest={present.manifest}
            graph={present.graph}
            settings={trialSettings}
            onTakeOver={(surface) => {
              const typeOf = (node: string, pin: string) => check?.nodes['']?.[node]?.outputs.find((o) => o.name === pin)?.type
              const r = takeOver(present.graph, surface, widgets, typeOf)
              if ('why' in r) {
                setNotice(ts.designer.takeOverFailed)
                return
              }
              const graph = withScreens(r.graph, r.graph.screens ?? {})
              edit((d) => ({ graph, manifest: withEngineFormat(d.manifest, graph) }))
              setInfo(ts.designer.takenOver(r.widgets, r.values))
              setTimeout(() => setInfo(''), 9000)
            }}
            onTry={() => {
              setLayout({ trialOpen: true })
              setForce((n) => n + 1)
            }}
            screens={present.graph.screens ?? {}}
            specs={widgets}
            locale={locale}
            draft={id}
            assets={assets}
            inLogic={new Set(inLogic)}
            logicFor={new Set(present.graph.nodes.filter((n) => n.card === KINDS.render).map((n) => String(n.config?.surface)))}
            handled={new Set(present.graph.nodes.filter((n) => n.card === KINDS.action).map((n) => `${n.config?.surface}.${n.config?.action}`))}
            faulty={check?.error?.screen && check.error.widget ? { screen: check.error.screen, widget: check.error.widget } : undefined}
            leftOpen={layout.leftOpen}
            rightOpen={layout.rightOpen}
            assetUrl={(name) => `/api/v1/admin/blueprints/drafts/${encodeURIComponent(id)}/assets/${encodeURIComponent(name)}`}
            onChange={(screens: Record<string, Screen>) =>
              edit((d) => {
                const graph = withScreens(d.graph, screens)
                return { graph, manifest: withEngineFormat(d.manifest, graph) }
              })
            }
            onLogic={openLogic}
            onHandler={addHandler}
            onScreen={setDesignSurface}
            onManifest={(m) => edit((d) => ({ ...d, manifest: m }))}
            onRemoveScreen={(name) =>
              edit((d) => {
                const screens = { ...(d.graph.screens ?? {}) }
                delete screens[name]
                return { graph: withScreens(d.graph, screens), manifest: { ...d.manifest, surfaces: (d.manifest.surfaces ?? []).filter((x) => x.name !== name) } }
              })
            }
          />
        </Suspense>
      )}
      {mode === 'module' && (
        <ModulePage>
          <Suspense fallback={null}>
            <ModuleForm draft={id} manifest={present.manifest} check={check} onChange={(m) => edit((d) => ({ ...d, manifest: m }))} onAssets={() => setAssetsRound((n) => n + 1)} />
          </Suspense>
        </ModulePage>
      )}
      <div
        hidden={mode !== 'logic'}
        className={styles.workspace}
        /* i18n-ignore: CSS values */
        style={{
          gridTemplateColumns: [layout.leftOpen && `${layout.left}px var(--sp-2)`, 'minmax(0, 1fr)', layout.rightOpen && `var(--sp-2) ${layout.right}px`].filter(Boolean).join(' '), // i18n-ignore: CSS values
        }}
      >
        {layout.leftOpen && (
          <>
            <aside className={styles.left}>
              <SplitPane
                name="logic"
                base={0.4}
                top={<Structure graph={present.graph} current={fn} onOpen={(f) => { setFn(f); setSelected(null); setPending(null) }} onChange={(g) => edit((d) => ({ ...d, graph: g }))} />}
                bottom={<Palette cards={logicCards} locale={locale} inFunction={fn !== ''} docs={docs} onAdd={add} />}
              />
            </aside>
            <PanelHandle side="left" width={layout.left} onWidth={(w) => setLayout({ left: w })} />
          </>
        )}
        <Suspense fallback={null}>
          <Canvas
            scope={scope}
            infos={infos}
            cards={byKind}
            locale={locale}
            selected={selected}
            pending={pending}
            current={step && (step.function ?? '') === fn ? step.node : null}
            values={values}
            focus={focus}
            arranged={arranged}
            catalogue={logicCards}
            inFunction={fn !== ''}
            docs={docs}
            explainError={(err) => explain(err, namer(fn))}
            onRefused={(pin, want, got) => {
              const why = ts.why.wrongType(pinLabel(pin), typeLabel(want), typeLabel(got))
              setNotice(`${why.text} ${why.fix}`)
              setTimeout(() => setNotice(''), 9000)
            }}
            stops={stops}
            canPaste={canPaste}
            onAdd={addAt}
            onDuplicate={duplicate}
            onMoveMany={(places) => editScope((sc) => ({ ...sc, nodes: sc.nodes.map((n) => (places[n.id] ? { ...n, at: places[n.id] } : n)) }))}
            onRemoveMany={(ids) => {
              editScope((sc) => removeNodes(sc, new Set(ids)))
              setSelected(null)
            }}
            onDuplicateMany={(ids) => editScope((sc) => duplicateMany(sc, ids))}
            onEdit={(change) => editScope(change)}
            onCopy={copy}
            onPaste={(at) => paste(at ?? undefined)}
            onDetach={(id) => editScope((sc) => ({ ...sc, links: sc.links.filter((l) => pinOf(l.from).node !== id && pinOf(l.to).node !== id) }))}
            onToggleStop={(id) => {
              const next = new Set(stops)
              if (next.has(id)) next.delete(id)
              else next.add(id)
              setStops(next)
            }}
            onComment={(id) => {
              setSelected(id)
              setTab('card')
              setTimeout(() => document.querySelector<HTMLTextAreaElement>('[data-comment]')?.focus(), 50)
            }}
            onTidy={tidy}
            onExtract={(ids) => {
              const typeOf = (node: string, pin: string) => check?.nodes[fn]?.[node]?.outputs.find((o) => o.name === pin)?.type
              const r = extractFunction(present.graph, fn, ids, typeOf)
              if ('why' in r) {
                setNotice(ts.extract[r.why])
                setTimeout(() => setNotice(''), 9000)
                return
              }
              edit((d) => ({ ...d, graph: r.graph }))
              setSelected(r.call)
              setInfo(ts.extract.done(ids.length, r.name))
              setTimeout(() => setInfo(''), 9000)
            }}
            onSelect={(n) => {
              setSelected(n)
              if (n) setTab('card')
            }}
            onPending={setPending}
            onConnect={(from, to, exec) => {
              editScope((s) => connect(s, from, to, exec))
              setPending(null)
            }}
            onUnlink={(to) => editScope((s) => ({ ...s, links: s.links.filter((l) => l.to !== to) }))}
            onMove={(n, at) => editScope((s) => moveNode(s, n, at))}
            onRemove={(n) => {
              editScope((s) => removeNodes(s, new Set([n])))
              setSelected(null)
            }}
          />
        </Suspense>
        {layout.rightOpen && <PanelHandle side="right" width={layout.right} onWidth={(w) => setLayout({ right: w })} />}
        <aside className={styles.right} hidden={!layout.rightOpen}>
          <div className={styles.panel}>
            {node ? (
                <>
                  <Inspector
                    key={`${fn}.${node.id}`}
                    node={node}
                    info={infos[node.id]}
                    card={byKind[node.card]}
                    scope={scope}
                    locale={locale}
                    doc={docs?.[node.card]}
                    titleOf={namer(fn).card}
                    why={infos[node.id]?.error ? explain(infos[node.id].error!, namer(fn)) : undefined}
                    stop={stops.has(node.id)}
                    onStop={(on) => {
                      const next = new Set(stops)
                      if (on) next.add(node.id)
                      else next.delete(node.id)
                      setStops(next)
                    }}
                    onChange={(change) => editScope((s) => updateNode(s, node.id, change))}
                    onRemove={() => {
                      editScope((s) => removeNodes(s, new Set([node.id])))
                      setSelected(null)
                    }}
                    onUnlink={(to) => editScope((s) => ({ ...s, links: s.links.filter((l) => l.to !== to) }))}
                    assets={assets}
                    refs={refs}
                  />
                </>
              ) : (
                <ModuleSummary
                  scope={scope}
                  cards={byKind}
                  manifest={present.manifest}
                  check={check}
                  problems={problems.length}
                  locale={locale}
                  onGo={(nid) => {
                    setSelected(nid)
                    setFocus((f) => ({ id: nid, round: (f?.round ?? 0) + 1 }))
                  }}
                />
              )}
          </div>
        </aside>
      </div>

      {layout.trialOpen && (
        <Suspense fallback={null}>
          <TrialDrawer
            draft={id}
            manifest={present.manifest}
            graph={present.graph}
            settings={trialSettings}
            onSettings={(st) => {
              setTrialSettings(st)
              const secret = new Set((present.manifest.settings ?? []).filter((x) => x.type === 'secret').map((x) => x.key))
              writeTrial(id, Object.fromEntries(Object.entries(st).filter(([k]) => !secret.has(k))))
            }}
            surface={designSurface ?? present.manifest.surfaces?.[0]?.name}
            force={force}
            blocked={blocked}
            stops={stops}
            onStep={(st) => {
              setStep(st)
              if (st) {
                setMode('logic')
                setFn(st.function ?? '')
                setSelected(null)
                setFocus((f) => ({ id: st.node, round: (f?.round ?? 0) + 1 }))
              }
            }}
            eventLabel={eventName}
            cardLabel={(k) => label(byKind[k]?.label, locale) || k}
            height={layout.trial}
            onHeight={(h) => setLayout({ trial: h })}
            onClose={() => setLayout({ trialOpen: false })}
          />
        </Suspense>
      )}
      {submitting && (
        <Suspense fallback={null}>
          <SubmitDialog draft={id} onClose={() => setSubmitting(false)} />
        </Suspense>
      )}
      {offer && (
        <Dialog label={ts.confirm.title(offer.name)} onClose={() => setOffer(null)}>
          <div className={styles.confirm}>
            <h2>{ts.confirm.title(offer.name)}</h2>
            {offer.installed_version && <p>{ts.confirm.replaces(offer.installed_version)}</p>}
            <p>{ts.confirm.lead}</p>
            <h3 className={styles.confirmHead}>{t.server.modules.store.mayDo}</h3>
            <OfferCapabilities caps={offer} official />
            {offer.update && offer.added_capabilities.length > 0 && (
              <p className={styles.confirmWider}>{t.server.modules.store.widened(offer.added_capabilities.map(addedLabel).join(', '))}</p>
            )}
            <label className={styles.confirmCheck}>
              <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} />
              {ts.confirm.accept}
            </label>
            <div className={styles.confirmActions}>
              <Button variant="secondary" onClick={() => setOffer(null)}>
                {ts.confirm.cancel}
              </Button>
              <Button
                variant="contrast"
                busy={store.busy}
                disabled={!confirmed}
                onClick={async () => {
                  const ok = await store.install(offer, confirmed)
                  if (ok) {
                    setOffer(null)
                    setInstalled(true)
                  }
                }}
              >
                {ts.confirm.install}
              </Button>
            </div>
            {store.error && <p className={styles.problem}>{store.error}</p>}
          </div>
        </Dialog>
      )}
    </div>
  )
}
