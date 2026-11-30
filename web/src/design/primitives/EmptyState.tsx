import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import styles from './EmptyState.module.css'

/** Nothing to show yet: what this place is for, and the way to fill it (frontend.md §3.7). */
export function EmptyState({ icon: Icon, title, text, action, tone }: { icon: LucideIcon; title: string; text?: ReactNode; action?: ReactNode; tone?: 'calm' | 'neutral' }) {
  return (
    <div className={styles.empty} data-tone={tone ?? 'neutral'}>
      <span className={styles.icon} aria-hidden="true">
        <Icon size={24} strokeWidth={1.6} />
      </span>
      <p className={styles.title}>{title}</p>
      {text && <p className={styles.text}>{text}</p>}
      {action && <div className={styles.action}>{action}</div>}
    </div>
  )
}
