import type { LucideIcon } from 'lucide-react'
import { useId } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { useFollowHeight } from './accountMotion'
import styles from './Account.module.css'

/** Holds what may grow or shrink (a form, a list): the page below follows instead of jumping. */
export function Follow({ children }: { children: ReactNode }) {
  const { outer, inner } = useFollowHeight()
  return (
    <div ref={outer} className={styles.follow}>
      <div ref={inner}>{children}</div>
    </div>
  )
}

/** A family of settings: what it is about on the left, its settings on the right; stacked when the room is narrow. */
export function Group({ title, hint, i = 0, children }: { title: string; hint?: string; i?: number; children: ReactNode }) {
  const id = useId()
  return (
    <section className={styles.group} aria-labelledby={id} style={{ '--i': i } as CSSProperties}>
      <header className={styles.groupHead}>
        <h3 id={id}>{title}</h3>
        {hint && <p>{hint}</p>}
      </header>
      <div className={styles.groupBody}>{children}</div>
    </section>
  )
}

/**
 * One setting: its words, then its control. `toggle`: the control is a switch and the whole
 * row turns it, words included.
 */
export function Setting({ label, hint, toggle, children }: { label: string; hint?: string; toggle?: boolean; children: ReactNode }) {
  const Row = toggle ? 'label' : 'div'
  return (
    <Row className={styles.setting} data-toggle={toggle || undefined}>
      <span className={styles.words}>
        <span className={styles.label}>{label}</span>
        {hint && <span className={styles.hint}>{hint}</span>}
      </span>
      <span className={styles.control}>{children}</span>
    </Row>
  )
}

/** One way in, or one thing kept: its icon, what it is, how it stands, and what can be done; `children` opens under it. */
export function Entry({ icon: Icon, title, hint, state, on, action, children, i = 0 }: { icon: LucideIcon; title: string; hint?: ReactNode; state?: string; on?: boolean; action?: ReactNode; children?: ReactNode; i?: number }) {
  return (
    <div className={styles.entry} style={{ '--i': i } as CSSProperties}>
      <Follow>
        <div className={styles.entryRow}>
          <span className={styles.entryIcon} data-on={on || undefined} aria-hidden="true">
            <Icon size={20} strokeWidth={1.7} />
          </span>
          <div className={styles.entryWords}>
            <div className={styles.entryTitle}>
              <h3>{title}</h3>
              {state && (
                <span className={styles.state} data-on={on || undefined}>
                  {state}
                </span>
              )}
            </div>
            {hint && <p className={styles.hint}>{hint}</p>}
          </div>
          {action && <div className={styles.entryAction}>{action}</div>}
        </div>
        {children && <div className={styles.entryOpen}>{children}</div>}
      </Follow>
    </div>
  )
}
