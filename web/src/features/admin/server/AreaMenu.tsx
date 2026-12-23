import { Server } from 'lucide-react'
import { useRef } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { t } from '../../../i18n'
import { useSlidingIndicator } from '../../../lib/motion'
import { stateOf } from './areaState'
import type { Tone } from './areaState'
import { icons, outside, routeOf, SERVER_ROUTE } from './sections'
import type { MapId, SectionId } from './sections'
import type { Area } from './useArea'
import styles from './ServerArea.module.css'

/** The sections beside the one that is open: the map, folded. Each keeps its icon, which travels from one to the other. */
export function AreaMenu({ id, area }: { id: SectionId; area: Area }) {
  const ta = t.server.area
  const root = useRef<HTMLElement>(null)
  const pill = useSlidingIndicator(root, '[aria-current="page"]', id) // i18n-ignore: selector

  const item = (s: SectionId, state?: { tone: Tone; text: string }) => {
    const Icon = icons[s]
    const alert = state?.tone === 'warn' || state?.tone === 'danger'
    return (
      <li key={s}>
        <Link to={routeOf(s)} viewTransition className={styles.item} aria-current={s === id ? 'page' : undefined}>
          <span className={styles.itemIcon} style={{ viewTransitionName: `srv-${s}` } as CSSProperties} aria-hidden="true">
            <Icon size={17} strokeWidth={1.8} />
          </span>
          <span className={styles.itemName}>{ta.sections[s].title}</span>
          {alert && (
            <span className={styles.itemDot} data-tone={state.tone}>
              <span className="visually-hidden">{`, ${state.text}`}</span>
            </span>
          )}
        </Link>
      </li>
    )
  }
  const group = (title: string, ids: readonly MapId[]) => (
    <div className={styles.group} role="group" aria-label={title}>
      <p className={styles.groupName} aria-hidden="true">
        {title}
      </p>
      <ul>{ids.map((s) => item(s, stateOf(s, area.data)))}</ul>
    </div>
  )

  return (
    <nav className={styles.menu} ref={root} aria-label={ta.nav}>
      <span className={styles.pill} style={pill} aria-hidden="true" />
      <ul>
        <li>
          <Link to={SERVER_ROUTE} viewTransition className={styles.item}>
            <span className={styles.itemIcon} aria-hidden="true">
              <Server size={17} strokeWidth={1.8} />
            </span>
            <span className={styles.itemName}>{ta.home}</span>
          </Link>
        </li>
        {item('general')}
      </ul>
      {group(ta.inside, area.inside)}
      {group(ta.outside, outside)}
    </nav>
  )
}
