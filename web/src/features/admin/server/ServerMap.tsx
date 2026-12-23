import { ArrowRight, Check, ChevronRight, CircleAlert, Tag } from 'lucide-react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import type { CSSProperties, RefObject } from 'react'
import { Link } from 'react-router-dom'
import { serverInfoResource } from '../../../api/resources/admin'
import { useResource } from '../../../api/store'
import { Skeleton } from '../../../design/primitives/Skeleton'
import { formatUptime, t } from '../../../i18n'
import { PageHeader } from '../ui'
import { stateOf } from './areaState'
import type { Attention, NodeState, Tone } from './areaState'
import type { Report } from './report'
import { icons, outside, routeOf } from './sections'
import type { MapId, SectionId } from './sections'
import type { Area } from './useArea'
import area from './ServerArea.module.css'
import styles from './ServerMap.module.css'
import { peerOf } from '../links/linkData'

/*
 * The server's overview: the machine in the middle, what runs in it on one
 * side, what it is tied to on the other. Each cable tells how that part is
 * doing: whole when it works, faint dashes when nothing is set up there,
 * amber or red on a problem, moving only while something is being done.
 */

/** The arrival is played once: coming back to the map finds it in place. */
let seen = false

export function ServerMap({ area, from }: { area: Area; from: SectionId | null }) {
  const ta = t.server.area
  const { data, todo, reading, inside } = area
  const [still] = useState(seen)
  const [active, setActive] = useState<MapId | null>(null)
  const root = useRef<HTMLElement>(null)
  useEffect(() => {
    seen = true
  }, [])
  // Back from a section: the keyboard finds its place again.
  useEffect(() => {
    if (from) root.current?.querySelector<HTMLElement>(`[data-node="${from}"] a, a[data-node="${from}"]`)?.focus({ preventScroll: true })
  }, [from])

  const states = Object.fromEntries([...inside, ...outside].map((id) => [id, stateOf(id, data)])) as Record<MapId, NodeState | undefined>
  const worst: Tone = reading ? 'unknown' : (todo[0]?.tone ?? 'ok')
  const side = (title: string, ids: readonly MapId[], name: string) => (
    <Side title={title} name={name}>
      {ids.map((id, i) => (
        <Node key={id} id={id} order={i} state={states[id]} onActive={setActive} peers={id === 'links' ? data.links?.map(peerOf) : undefined} />
      ))}
    </Side>
  )

  return (
    <>
      <header className={styles.head}>
        <PageHeader title={t.server.machine.title} />
        <p className={styles.verdict} data-tone={worst} role="status">
          {reading ? null : todo.length ? <CircleAlert size={18} aria-hidden="true" /> : <Check size={18} strokeWidth={2.4} aria-hidden="true" />}
          <span key={todo.length} className={styles.verdictText}>{reading ? ta.verdict.reading : todo.length ? ta.verdict.issues(todo.length) : ta.verdict.good}</span>
        </p>
      </header>
      {todo.length > 0 && <Todo items={todo} />}
      <nav className={styles.map} ref={root} aria-label={ta.nav} data-still={still || undefined}>
        <Cables root={root} inside={inside} states={states} active={active} />
        {side(ta.inside, inside, 'in')}
        <Machine report={data.report} inside={inside} states={states} tone={worst} />
        {side(ta.outside, outside, 'out')}
      </nav>
    </>
  )
}

/* ---------- What asks for a decision ---------- */

function Todo({ items }: { items: Attention[] }) {
  const head = useId()
  return (
    <section className={styles.todo} aria-labelledby={head}>
      <h2 id={head}>{t.server.area.todo}</h2>
      <ul>
        {items.map((a, i) => (
          <li key={a.id} className={styles.todoItem} style={{ '--i': i } as CSSProperties}>
            <Link to={a.to} viewTransition className={styles.todoRow} data-tone={a.tone}>
              <a.icon size={19} strokeWidth={1.8} aria-hidden="true" />
              <span className={styles.todoText}>
                <b>{a.title}</b>
                <span>{a.detail}</span>
              </span>
              <ArrowRight size={17} className={styles.todoGo} aria-hidden="true" />
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

/* ---------- The sides ---------- */

function Side({ title, name, children }: { title: string; name: string; children: React.ReactNode }) {
  const head = useId()
  return (
    <div className={styles.side} data-side={name}>
      <h2 id={head} className={styles.sideName}>
        {title}
      </h2>
      <ul aria-labelledby={head}>{children}</ul>
    </div>
  )
}

function Node({ id, state, order, peers, onActive }: { id: MapId; state?: NodeState; order: number; peers?: string[]; onActive: (id: MapId | null) => void }) {
  const Icon = icons[id]
  return (
    <li className={styles.node} data-node={id} data-tone={state?.tone ?? 'unknown'} style={{ '--i': order } as CSSProperties}>
      <Link
        to={routeOf(id)}
        viewTransition
        onPointerEnter={() => onActive(id)}
        onPointerLeave={() => onActive(null)}
        onFocus={() => onActive(id)}
        onBlur={() => onActive(null)}
      >
        <span className={`${styles.nodeIcon} ${area.flying}`} style={{ viewTransitionName: `srv-${id}` } as CSSProperties} aria-hidden="true">
          <Icon size={19} strokeWidth={1.7} />
        </span>
        <span className={styles.nodeText}>
          <b>{t.server.area.sections[id].title}</b>
          {state ? (
            <span key={state.text} className={styles.nodeState}>
              {state.text}
            </span>
          ) : (
            <Skeleton width={120} height={13} />
          )}
          {peers && peers.length > 0 && <span className={styles.peers}>{peers.slice(0, 3).join(', ') + (peers.length > 3 ? '…' : '')}</span>}
        </span>
        <ChevronRight size={17} className={styles.nodeGo} aria-hidden="true" />
      </Link>
      <span className={styles.plug} data-plug={id} aria-hidden="true" />
    </li>
  )
}

/* ---------- The machine ---------- */

const osLabel: Record<string, string> = { linux: 'Linux', windows: 'Windows', darwin: 'macOS', freebsd: 'FreeBSD' }

function Machine({ report: r, inside, states, tone }: { report: Report | null | undefined; inside: readonly MapId[]; states: Record<MapId, NodeState | undefined>; tone: Tone }) {
  const tm = t.server.machine
  const tl = tm.live
  const info = useResource(serverInfoResource).data
  const facts: [string, string][] = r
    ? [
        [tl.system, `${osLabel[r.os] ?? r.os} · ${r.arch}`],
        [tm.processor, tl.logicalCores(r.cpus)],
        [tm.build, r.build.replace(/T[\d:.]+Z$/, '') || '—'],
        ['Go', r.go_version.replace(/^go/, '')], // i18n-ignore: language name
      ]
    : []
  const ports = (ids: readonly MapId[], name: string) => (
    <span className={styles.ports} data-side={name} aria-hidden="true">
      {ids.map((id, i) => (
        <i key={id} data-port={id} data-tone={states[id]?.tone ?? 'unknown'} style={{ '--i': i } as CSSProperties} />
      ))}
    </span>
  )
  return (
    <section className={styles.machine} data-tone={tone} aria-label={tl.identity}>
      <div className={styles.chassis}>
        {ports(inside, 'in')}
        {ports(outside, 'out')}
        <svg className={styles.mark} viewBox="0 0 32 32" aria-hidden="true">
          <path d="M7 4.5c0-1.6 1.7-2.5 3-1.7l17 10.6c1.3.8 1.3 2.6 0 3.4L10 27.4c-1.3.8-3-.1-3-1.7z" fill="currentColor" />
        </svg>
        <p className={styles.name}>{info?.name || t.common.brand}</p>
        <p className={styles.version}>
          {t.common.brand} <span className="tabular">{r?.version ?? info?.version ?? ''}</span>
        </p>
        <p className={styles.uptime}>
          <span className={styles.light} aria-hidden="true">
            <i className={styles.halo} />
          </span>
          {r ? tm.upSince(formatUptime(r.uptime_ms)) : r === null ? tl.failed : tl.reading}
        </p>
        <span className={styles.vents} aria-hidden="true" />
      </div>
      {facts.length > 0 && (
        <dl className={styles.facts}>
          {facts.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      )}
      <Link to={routeOf('general')} viewTransition className={styles.rename} data-node="general">
        <span className={area.flying} style={{ viewTransitionName: 'srv-general' } as CSSProperties} aria-hidden="true">
          <Tag size={15} strokeWidth={1.9} />
        </span>
        {t.server.area.rename}
      </Link>
    </section>
  )
}

/* ---------- The cables ---------- */

/** Where an element's centre is in `root`, whatever moves it: the entrance does not bend the cables. */
function centreIn(el: HTMLElement, root: HTMLElement) {
  let x = el.offsetWidth / 2
  let y = el.offsetHeight / 2
  for (let e: HTMLElement | null = el; e && e !== root; e = e.offsetParent as HTMLElement | null) {
    x += e.offsetLeft
    y += e.offsetTop
  }
  return { x, y }
}

function Cables({ root, inside, states, active }: { root: RefObject<HTMLElement | null>; inside: readonly MapId[]; states: Record<MapId, NodeState | undefined>; active: MapId | null }) {
  const [paths, setPaths] = useState<{ id: MapId; d: string; order: number }[]>([])
  const measure = useCallback(() => {
    const el = root.current
    if (!el) return
    const next: typeof paths = []
    for (const ids of [inside, outside])
      ids.forEach((id, order) => {
        const plug = el.querySelector<HTMLElement>(`[data-plug="${id}"]`)
        const port = el.querySelector<HTMLElement>(`[data-port="${id}"]`)
        // Stacked on a phone: the list has its own line, no cable is drawn.
        if (!plug || !port || !port.offsetParent) return
        const a = centreIn(plug, el)
        const b = centreIn(port, el)
        const bend = (b.x - a.x) * 0.55
        next.push({ id, order, d: `M${a.x} ${a.y}C${a.x + bend} ${a.y} ${b.x - bend} ${b.y} ${b.x} ${b.y}` })
      })
    setPaths((was) => (JSON.stringify(was) === JSON.stringify(next) ? was : next))
  }, [root, inside])
  useEffect(() => {
    // Told at once of each part's size, then of every change.
    const sizes = new ResizeObserver(measure)
    if (root.current) {
      sizes.observe(root.current)
      for (const part of root.current.children) if (part instanceof HTMLElement) sizes.observe(part)
    }
    return () => sizes.disconnect()
  }, [measure, root])
  return (
    <svg className={styles.cables} aria-hidden="true">
      {paths.map(({ id, d, order }) => (
        <g key={id} data-tone={states[id]?.tone ?? 'unknown'} data-on={active === id || undefined} style={{ '--i': order } as CSSProperties}>
          <path d={d} pathLength={states[id]?.tone === 'quiet' || !states[id] ? undefined : 1} className={styles.cable} />
          {states[id]?.tone === 'busy' && <path d={d} className={styles.flow} />}
        </g>
      ))}
    </svg>
  )
}
