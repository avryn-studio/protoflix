import { ChevronRight } from 'lucide-react'
import { useId } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import type { LucideIcon } from 'lucide-react'
import styles from './ModuleTile.module.css'
import { moveInWall } from './modulesMeta'

/*
 * One piece of the set (modules, offers, repositories): a card cousin of the
 * libraries', its colour drawn as a band with its icon tilted large. A tile
 * that is on is lit in its colour; off, the band stays grey. The whole tile
 * opens it; a switch or a button in its corner stays its own control.
 */
export function Tile({
  hue,
  icon: Icon,
  lit,
  name,
  badges,
  text,
  status,
  corner,
  tone,
  label,
  current,
  onOpen,
  id,
  i = 0,
}: {
  hue: string
  icon: LucideIcon
  lit: boolean
  name: string
  badges?: ReactNode
  text: string
  status?: ReactNode
  /** A control of its own, over the band (the module's switch). */
  corner?: ReactNode
  /** warning or danger: the tile asks for a hand. */
  tone?: 'warning' | 'danger'
  label?: string
  current?: boolean
  onOpen: () => void
  /** What it stands for (a module's id), to find its tile again. */
  id?: string
  /** Its rank, for the entrance in cascade. */
  i?: number
}) {
  const desc = useId()
  return (
    <li className={styles.tile} data-module={id} data-lit={lit || undefined} data-tone={tone} style={{ '--hue': hue, '--i': Math.min(i, 12) } as CSSProperties}>
      <span className={styles.scene} aria-hidden="true">
        <Icon className={styles.glyph} strokeWidth={1.1} />
      </span>
      <span className={styles.mark} aria-hidden="true">
        <Icon size={20} strokeWidth={1.8} />
      </span>
      {corner && <span className={styles.corner}>{corner}</span>}
      <div className={styles.body}>
        <p className={styles.title}>
          <button className={styles.open} data-row onClick={onOpen} aria-label={label} aria-describedby={desc} aria-current={current || undefined}>
            {name}
          </button>
          {badges}
        </p>
        <p className={styles.text} id={desc}>
          {text}
        </p>
        <div className={styles.foot}>
          {status}
          <ChevronRight size={16} className={styles.chevron} aria-hidden="true" />
        </div>
      </div>
    </li>
  )
}

/** A family of tiles: its name, its count, what it is for. */
export function Family({ id, title, hint, count, children, action }: { id: string; title: string; hint?: string; count?: number; children: ReactNode; action?: ReactNode }) {
  return (
    <section className={styles.family} aria-labelledby={id}>
      <header className={styles.familyHead}>
        <h2 id={id}>
          {title}
          {count !== undefined && <span className="tabular">{count}</span>}
        </h2>
        {hint && <p>{hint}</p>}
        {action && <span className={styles.familyAction}>{action}</span>}
      </header>
      <ul className={styles.wall} onKeyDown={moveInWall}>
        {children}
      </ul>
    </section>
  )
}

/** A state in words, with its mark: never by colour alone. */
export function TileState({ tone, icon: Icon, children }: { tone?: 'success' | 'warning' | 'danger' | 'info' | 'muted'; icon?: LucideIcon; children: ReactNode }) {
  return (
    <span className={styles.state} data-tone={tone}>
      {Icon ? <Icon size={13} aria-hidden="true" /> : <span className={styles.dot} aria-hidden="true" />}
      {children}
    </span>
  )
}
