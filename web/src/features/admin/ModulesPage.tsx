import { AlertTriangle, CloudOff, SearchX } from 'lucide-react'
import { lazy, Suspense, useEffect, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { buttonClass } from '../../design/primitives/buttonClass'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Skeleton } from '../../design/primitives/Skeleton'
import { Switch } from '../../design/primitives/Switch'
import { useCatalog } from '../../lib/catalog'
import type { Catalog, Module, ModuleCategory } from '../../lib/catalog'
import { updateFor, useModuleStore } from '../../lib/moduleStore'
import type { ModuleOffer } from '../../lib/moduleStore'
import { t } from '../../i18n'
import { CatalogView, Search, SourcesView } from './ModuleCatalog'
import { ModuleDetail } from './ModuleDetail'
import { Family, Tile, TileState } from './ModuleTile'
import { useToggle } from './moduleToggle'
import type { Open } from './moduleToggle'
import { ModuleFlow } from './ModuleFlow'
import type { FlowStart } from './ModuleFlow'
import parts from './ModuleParts.module.css'
import styles from './ModulesPage.module.css'
import { categoryLabel, isEngine, lookOf, needsAttention, stateLabel } from './modulesMeta'
import { PageHeader } from './ui'

/*
 * The module library (ADR 0022, 0024): optional features of ProtoFlix, built
 * in or installed. Three views under one header: what this server has (a
 * list beside the chosen module's detail, as system settings are), what
 * the repositories offer, and the repositories. The list stays readable
 * with dozens of modules: searched, filtered, grouped by what they do.
 */

type View = 'installes' | 'catalogue' | 'depots'
type Filter = 'all' | 'on' | 'attention' | 'off'

const order: ModuleCategory[] = ['acquisition', 'live_tv', 'metadata', 'music', 'system']
const filters: Record<Filter, (m: Module) => boolean> = {
  all: () => true,
  on: (m) => m.state !== 'disabled' || isEngine(m),
  attention: needsAttention,
  off: (m) => m.state === 'disabled' && !isEngine(m),
}
// i18n-ignore: CSS selectors
const TYPING = 'input, textarea, select, [contenteditable]'
// i18n-ignore: CSS selector
const SEARCH = '#modules-view input[type="search"]'
const matches = (m: Module, q: string) => !q || [m.name, m.description, categoryLabel(m.category).title].some((x) => x.toLocaleLowerCase().includes(q.toLocaleLowerCase()))

/** What a tile says at its foot: the state in words when it asks for a hand, else on or off; and a newer version. */
function ModuleStatus({ m, update }: { m: Module; update?: ModuleOffer }) {
  const tm = t.server.modules
  if (isEngine(m) && m.state === 'disabled')
    return (
      <>
        <TileState tone="success">{tm.engineServes}</TileState>
        {update && <TileState tone="info">{tm.store.updateBadge(update.version)}</TileState>}
      </>
    )
  const asks = m.state === 'needs_setup' || m.state === 'error' || m.state === 'unavailable'
  return (
    <>
      {asks ? (
        <TileState tone={m.state === 'needs_setup' ? 'warning' : 'danger'} icon={AlertTriangle}>
          {stateLabel(m.state)}
        </TileState>
      ) : (
        <TileState tone={m.state === 'disabled' ? 'muted' : 'success'}>{stateLabel(m.state)}</TileState>
      )}
      {/* A newer version, said where the module is: its panel installs it. */}
      {update && <TileState tone="info">{tm.store.updateBadge(update.version)}</TileState>}
    </>
  )
}

/** One module of the wall: lit while it is on; its switch in the corner, the rest of it opens its panel. */
function ModuleTile({ m, catalog, current, onOpen, flow, update, i }: { m: Module; catalog: Catalog; current: boolean; onOpen: () => void; flow: Open; update?: ModuleOffer; i: number }) {
  const sw = useToggle(m, catalog, flow)
  const tm = t.server.modules
  const { hue, icon } = lookOf(m)
  return (
    <Tile
      hue={hue}
      icon={icon}
      lit={sw.on || isEngine(m)}
      name={m.name}
      i={i}
      current={current}
      onOpen={onOpen}
      id={m.id}
      label={tm.rowLabel(m.name, isEngine(m) && m.state === 'disabled' ? tm.engineServes : stateLabel(m.state))}
      tone={m.state === 'needs_setup' ? 'warning' : m.state === 'error' ? 'danger' : undefined}
      text={m.description}
      badges={
        <>
          {m.installation && !m.installation.official && <span className={parts.badge} data-tone="danger">{tm.thirdParty}</span>}
          {m.support === 'experimental' && <span className={parts.badge}>{tm.experimental}</span>}
        </>
      }
      status={<ModuleStatus m={m} update={update} />}
      corner={isEngine(m) ? undefined : <Switch label={sw.on ? tm.disableName(m.name) : tm.enableName(m.name)} checked={sw.on} disabled={sw.busy || m.state === 'unavailable'} onChange={sw.toggle} />}
    />
  )
}

/** While the server's catalogue is read: the wall in its own shape. */
function Loading() {
  return (
    <div className={styles.loading} aria-busy="true" aria-label={t.common.loading}>
      <Skeleton shape="line" width="220px" height={22} />
      <div className={styles.loadingWall}>
        <Skeleton shape="card" height={200} count={4} />
      </div>
    </div>
  )
}

function InstalledView({ catalog, chosen, select, flow, store, filter, setFilter }: { catalog: Catalog; chosen: string | null; select: (id: string | null) => void; flow: Open; store: ReturnType<typeof useModuleStore>; filter: Filter; setFilter: (f: Filter) => void }) {
  const tm = t.server.modules
  const [q, setQ] = useState('')
  const all = catalog.modules
  const counts = Object.fromEntries((Object.keys(filters) as Filter[]).map((f) => [f, all.filter(filters[f]).length])) as Record<Filter, number>
  const shown = all.filter((m) => filters[filter](m) && matches(m, q))
  const groups = [...order, ...new Set(all.map((m) => m.category).filter((c) => !order.includes(c)))]
    .map((c) => ({ c, list: shown.filter((m) => m.category === c) }))
    .filter((g) => g.list.length > 0)
  // Its panel is open while it is in the address.
  const open = chosen ? all.find((m) => m.id === chosen) : undefined
  // A module uninstalled leaves the wall: its panel closes, and the focus goes to the next tile (else the one before).
  const removed = (id: string) => {
    const seen = groups.flatMap((g) => g.list)
    const i = seen.findIndex((m) => m.id === id)
    const next = seen[i + 1] ?? seen[i - 1]
    select(null)
    window.setTimeout(() => document.querySelector<HTMLButtonElement>(`#modules-view [data-module="${next?.id}"] [data-row]`)?.focus(), 80)
  }
  const tabs = (Object.keys(filters) as Filter[]).filter((f) => f !== 'attention' || counts.attention > 0)

  // A radio group: one tab stop, the arrows, Home and End move the choice (as Segmented does).
  // A filter that would show nothing stays in place, greyed, and is skipped.
  const usable = tabs.filter((f) => counts[f] > 0 || f === filter)
  const onFilterKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const i = usable.indexOf(filter)
    const to = { ArrowRight: i + 1, ArrowDown: i + 1, ArrowLeft: i - 1, ArrowUp: i - 1, Home: 0, End: usable.length - 1 }[e.key]
    if (to === undefined) return
    e.preventDefault()
    e.stopPropagation()
    const next = usable[(to + usable.length) % usable.length]
    setFilter(next)
    e.currentTarget.querySelector<HTMLButtonElement>(`[data-filter="${next}"]`)?.focus()
  }

  if (catalog.status === 'loading') return <Loading />
  if (catalog.status === 'failed')
    return (
      <EmptyState
        icon={CloudOff}
        title={tm.loadFailed}
        text={catalog.error}
        action={
          <Button variant="contrast" onClick={catalog.reload}>
            {t.common.retry}
          </Button>
        }
      />
    )

  let rank = 0
  return (
    <div className={styles.view} data-wall>
      <div className={styles.toolbar}>
        <Search value={q} onChange={setQ} label={tm.search} />
        <div className={styles.filters} role="radiogroup" aria-label={tm.filters.label} onKeyDown={onFilterKey}>
          {tabs.map((f) => (
            <button
              key={f}
              role="radio"
              aria-checked={filter === f}
              tabIndex={filter === f ? 0 : -1}
              data-filter={f}
              className={styles.filter}
              data-tone={f === 'attention' ? 'warning' : undefined}
              aria-disabled={!usable.includes(f) || undefined}
              onClick={() => usable.includes(f) && setFilter(f)}
            >
              {tm.filters[f]}
              <span className="tabular">{counts[f]}</span>
            </button>
          ))}
        </div>
      </div>
      {/* Said as the wall changes: searching and filtering are heard, not only seen. */}
      <p className="visually-hidden" aria-live="polite">
        {tm.results(shown.length)}
      </p>
      {catalog.error && (
        <p className={parts.error} role="alert">
          {catalog.error}
        </p>
      )}
      {/* Nothing to show: said, with the way back to everything. */}
      {groups.length === 0 && (
        <EmptyState
          icon={SearchX}
          title={q ? tm.noResult : tm.noneInFilter}
          text={q ? tm.noMatch(q) : undefined}
          action={
            <Button
              variant="secondary"
              size="sm"
              onClick={() => {
                setQ('')
                setFilter('all')
              }}
            >
              {q ? tm.clearSearch : tm.showAll}
            </Button>
          }
        />
      )}
      {groups.map((g) => (
        <Family key={g.c} id={`cat-${g.c}`} title={categoryLabel(g.c)?.title ?? g.c} hint={categoryLabel(g.c)?.hint} count={g.list.length}>
          {g.list.map((m) => (
            <ModuleTile key={m.id} m={m} catalog={catalog} current={m.id === open?.id} onOpen={() => select(m.id)} flow={flow} update={updateFor(store.overview, m.id)} i={rank++} />
          ))}
        </Family>
      ))}
      {open && (
        <Dialog placement="side" size="wide" labelledBy="module-name" onClose={() => select(null)}>
          <ModuleDetail m={open} all={all} catalog={catalog} store={store} flow={flow} onBack={() => select(null)} onRemoved={removed} />
        </Dialog>
      )}
    </div>
  )
}

// The editor of modules made without code (ADR 0038) loads only when opened.
const StudioPage = lazy(() => import('./studio/StudioPage').then((m) => ({ default: m.StudioPage })))

export function ModulesPage() {
  const [params] = useSearchParams()
  if (params.get('vue') === 'studio') {
    return (
      <Suspense
        fallback={
          <div className={styles.studioLoading} role="status" aria-label={t.server.studio.loading}>
            <Skeleton shape="line" width="40%" height={32} />
            <Skeleton shape="card" height={420} />
          </div>
        }
      >
        <StudioPage />
      </Suspense>
    )
  }
  return <Modules />
}

function Modules() {
  const catalog = useCatalog()
  // Opening the modules is looking at them: the repositories are read again when what is known is old.
  const store = useModuleStore({ autoCheck: true })
  const [params, setParams] = useSearchParams()
  const view: View = params.get('vue') === 'catalogue' ? 'catalogue' : params.get('vue') === 'depots' ? 'depots' : 'installes'
  const chosen = params.get('module')
  const go = (next: { vue?: View; module?: string | null }) => {
    const p = new URLSearchParams()
    const v = next.vue ?? view
    if (v !== 'installes') p.set('vue', v)
    // Another view starts on its own first item.
    const m = next.module !== undefined ? next.module : v === view ? chosen : null
    if (v !== 'depots' && m) p.set('module', m)
    setParams(p, { replace: true, preventScrollReset: true })
  }
  const [flow, setFlow] = useState<{ id: string; start: FlowStart } | null>(null)
  const [filter, setFilter] = useState<Filter>('all')
  // « / » goes to the search of the view, as in most tools; not while typing.
  useEffect(() => {
    const on = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || el.closest(TYPING)) return
      const search = document.querySelector<HTMLInputElement>(SEARCH)
      if (!search) return
      e.preventDefault()
      search.focus()
    }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [])
  const openFlow: Open = (id, start) => setFlow({ id, start })
  const tm = t.server.modules
  const updates = store.overview?.offers.filter((o) => o.update).length ?? 0
  const views: { id: View; label: string; count?: number; tone?: string }[] = [
    { id: 'installes', label: tm.tabs.installed, count: catalog.status === 'ready' ? catalog.modules.length : undefined },
    ...(store.overview
      ? [
          { id: 'catalogue' as View, label: tm.tabs.catalog, count: updates || undefined, tone: updates ? 'info' : undefined },
          { id: 'depots' as View, label: tm.tabs.sources, count: store.overview.sources.length },
        ]
      : []),
  ]
  // Arrows move between the tabs, as a tab list does.
  const onTabKey = (e: KeyboardEvent) => {
    const i = views.findIndex((v) => v.id === view)
    const j = e.key === 'ArrowRight' ? i + 1 : e.key === 'ArrowLeft' ? i - 1 : -2
    if (j === -2 || !views[(j + views.length) % views.length]) return
    const v = views[(j + views.length) % views.length]
    go({ vue: v.id })
    window.requestAnimationFrame(() => document.getElementById(`tab-${v.id}`)?.focus())
  }

  return (
    <div className={styles.page}>
      <PageHeader
        title={tm.title}
        description={tm.description}
        actions={
          <Link to="/admin/modules?vue=studio" className={buttonClass('secondary', 'sm')}>
            {t.server.studio.title}
          </Link>
        }
      />
      {(views.length > 1 || catalog.source === 'demo') && (
        <div className={styles.tabsRow}>
        <div className={styles.tabs} role="tablist" aria-label={tm.tabs.label} onKeyDown={onTabKey}>
          {views.map((v) => (
            <button
              key={v.id}
              id={`tab-${v.id}`}
              role="tab"
              aria-selected={view === v.id}
              aria-controls="modules-view"
              tabIndex={view === v.id ? 0 : -1}
              className={styles.tab}
              onClick={() => go({ vue: v.id })}
            >
              {v.label}
              {v.count !== undefined && (
                <span className={`${styles.tabCount} tabular`} data-tone={v.tone}>
                  {v.count}
                </span>
              )}
            </button>
          ))}
        </div>
        {catalog.source === 'demo' && <small className={styles.demo}>{tm.demo}</small>}
        </div>
      )}
      <div id="modules-view" role={views.length > 1 ? 'tabpanel' : undefined} aria-labelledby={views.length > 1 ? `tab-${view}` : undefined}>
        {view === 'installes' && <InstalledView catalog={catalog} chosen={chosen} select={(id) => go({ module: id })} flow={openFlow} store={store} filter={filter} setFilter={setFilter} />}
        {view === 'catalogue' && (
          <CatalogView store={store} chosen={chosen} select={(key) => go({ module: key })} onSources={() => go({ vue: 'depots' })} onOpenInstalled={(id) => go({ vue: 'installes', module: id })} />
        )}
        {view === 'depots' && <SourcesView store={store} />}
      </div>
      {flow && <ModuleFlow key={flow.id} id={flow.id} start={flow.start} catalog={catalog} onClose={() => setFlow(null)} />}
    </div>
  )
}
