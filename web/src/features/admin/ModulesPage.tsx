import { AlertTriangle, ChevronRight, CloudOff, SearchX } from 'lucide-react'
import { Fragment, lazy, Suspense, useEffect, useId, useState } from 'react'
import type { CSSProperties, KeyboardEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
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
import { Mark, ModuleDetail } from './ModuleDetail'
import { useReveal, useToggle } from './moduleToggle'
import type { Open } from './moduleToggle'
import { ModuleFlow } from './ModuleFlow'
import type { FlowStart } from './ModuleFlow'
import parts from './ModuleParts.module.css'
import styles from './ModulesPage.module.css'
import { categoryLabel, lookOf, moveInList, needsAttention, stateLabel } from './modulesMeta'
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
  on: (m) => m.state !== 'disabled',
  attention: needsAttention,
  off: (m) => m.state === 'disabled',
}
// i18n-ignore: CSS selectors
const TYPING = 'input, textarea, select, [contenteditable]'
// i18n-ignore: CSS selector
const SEARCH = '#modules-view input[type="search"]'
// i18n-ignore: CSS selector
const CURRENT_ROW = '#modules-view [data-row][aria-current="true"]'
const matches = (m: Module, q: string) => !q || [m.name, m.description, categoryLabel(m.category).title].some((x) => x.toLocaleLowerCase().includes(q.toLocaleLowerCase()))

/**
 * One module in the list: its mark, what it is, and, only when it asks for
 * a hand, its state in words under the name. On or off is the switch's
 * alone, in the neutral colour: the module's colour stays in its mark.
 */
function Row({ m, catalog, selected, onSelect, flow, update }: { m: Module; catalog: Catalog; selected: boolean; onSelect: () => void; flow: Open; update?: ModuleOffer }) {
  const sw = useToggle(m, catalog, flow)
  const tm = t.server.modules
  const { hue } = lookOf(m)
  const desc = useId()
  const asks = m.state === 'needs_setup' || m.state === 'error' || m.state === 'unavailable'
  return (
    <li className={styles.row} data-selected={selected || undefined} style={{ '--hue': hue } as CSSProperties}>
      <button className={styles.rowMain} data-row onClick={onSelect} aria-current={selected || undefined} aria-label={tm.rowLabel(m.name, stateLabel(m.state))} aria-describedby={desc}>
        <Mark m={m} />
        <span className={styles.rowText}>
          <span className={styles.rowName}>
            {m.name}
            {m.installation && !m.installation.official && <span className={parts.badge} data-tone="danger">{tm.thirdParty}</span>}
            {m.support === 'experimental' && <span className={parts.badge}>{tm.experimental}</span>}
            {/* A newer version, said where the module is: its page installs it. */}
            {update && (
              <span className={parts.badge} data-tone="info">
                {tm.store.updateBadge(update.version)}
              </span>
            )}
          </span>
          <span className={styles.rowDesc} id={desc}>
            {m.description}
          </span>
          {asks && (
            <span className={styles.rowState} data-state={m.state}>
              <AlertTriangle size={12} aria-hidden="true" />
              {stateLabel(m.state)}
            </span>
          )}
        </span>
        <ChevronRight size={16} className={styles.chevron} aria-hidden="true" />
      </button>
      <span className={styles.rowSwitch}>
        <Switch label={sw.on ? tm.disableName(m.name) : tm.enableName(m.name)} checked={sw.on} disabled={sw.busy || m.state === 'unavailable'} onChange={sw.toggle} />
      </span>
    </li>
  )
}

/** While the server's catalogue is read: the list and the detail in their own shapes. */
function Loading() {
  return (
    <div className={styles.split} aria-busy="true" aria-label={t.common.loading}>
      <div className={styles.listPane}>
        <Skeleton height={38} />
        <Skeleton height={56} count={6} />
      </div>
      <div className={`${styles.detailPane} ${styles.skeletonPane}`}>
        <Skeleton shape="card" height={420} />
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
  // On a wide screen a module is always shown: the one chosen, else the first that needs a hand, else the first.
  const open = all.find((m) => m.id === chosen) ?? all.find(needsAttention) ?? groups[0]?.list[0] ?? all[0]
  const pane = useReveal(open?.id)
  // A module uninstalled leaves the list: the next one is shown (else the one before), and the focus goes to it.
  const removed = (id: string) => {
    const seen = groups.flatMap((g) => g.list)
    const i = seen.findIndex((m) => m.id === id)
    const next = seen[i + 1] ?? seen[i - 1]
    select(next?.id ?? null)
    window.setTimeout(() => document.querySelector<HTMLButtonElement>(CURRENT_ROW)?.focus(), 60)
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

  return (
    <div className={styles.split} data-chosen={chosen ? true : undefined}>
      <div className={styles.listPane} onKeyDown={moveInList}>
        <div className={styles.listTools}>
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
        {/* Said as the list changes: searching and filtering are heard, not only seen. */}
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
          <section key={g.c} className={styles.group} aria-labelledby={`cat-${g.c}`}>
            <h2 id={`cat-${g.c}`} className={styles.groupTitle} title={categoryLabel(g.c)?.hint}>
              {categoryLabel(g.c)?.title ?? g.c}
              <span className="tabular">{g.list.length}</span>
            </h2>
            <ul className={styles.rows}>
              {g.list.map((m) => (
                <Row key={m.id} m={m} catalog={catalog} selected={m.id === open?.id} onSelect={() => select(m.id)} flow={flow} update={updateFor(store.overview, m.id)} />
              ))}
            </ul>
          </section>
        ))}
      </div>
      <div className={styles.detailPane} ref={pane}>
        {open && <ModuleDetail m={open} all={all} catalog={catalog} store={store} flow={flow} onBack={() => select(null)} onRemoved={removed} />}
      </div>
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
  const active = catalog.modules.filter((m) => m.state !== 'disabled').length
  const asking = catalog.modules.filter(needsAttention).length
  const summary: { f: Filter; text: string; tone?: string }[] = [
    { f: 'all', text: tm.installedN(catalog.modules.length) },
    { f: 'on', text: tm.activeN(active) },
    ...(asking ? [{ f: 'attention' as Filter, text: tm.attentionN(asking), tone: 'warning' }] : []),
  ]
  const showFilter = (f: Filter) => {
    setFilter(f)
    go({ vue: 'installes' })
  }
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
      {/* The counts under the title, each one a way into the list. Only once the server's list is there. */}
      {catalog.status === 'ready' && (
        <p className={styles.summary}>
          {summary.map((x, i) => (
            <Fragment key={x.f}>
              {i > 0 && <span aria-hidden="true">·</span>}
              <button className={styles.summaryItem} data-tone={x.tone} onClick={() => showFilter(x.f)}>
                {x.text}
              </button>
            </Fragment>
          ))}
          {catalog.source === 'demo' && <small>{tm.demo}</small>}
        </p>
      )}
      {views.length > 1 && (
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
