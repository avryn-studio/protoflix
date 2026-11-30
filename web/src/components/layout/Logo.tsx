import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { t } from '../../i18n'
import styles from './Logo.module.css'

type Props = {
  /** Folds the wordmark away, keeping only the play mark. */
  collapsed?: boolean
  /** When set, the logo is a toggle (management console) instead of a home link. */
  onToggle?: () => void
  expanded?: boolean
}

/**
 * When collapsed, the wordmark slides back into the play mark and
 * dissolves, as if the mark had swallowed it; it slides out again on return.
 */
export function Logo({ collapsed = false, onToggle, expanded }: Props) {
  const content: ReactNode = (
    <>
      <svg viewBox="0 0 32 32" className={styles.mark} aria-hidden="true">
        <path
          d="M7 4.5c0-1.6 1.7-2.5 3-1.7l17 10.6c1.3.8 1.3 2.6 0 3.4L10 27.4c-1.3.8-3-.1-3-1.7z"
          fill="var(--accent)"
        />
      </svg>
      <span className={styles.word} aria-hidden="true" data-collapsed={collapsed || undefined}>
        <span className={styles.inner}>
          {/* i18n-ignore: the brand */}
          Proto<span className={styles.flix}>Flix</span>
        </span>
      </span>
    </>
  )

  if (onToggle) {
    return (
      <button
        type="button"
        className={styles.logo}
        data-rail-toggle=""
        aria-expanded={expanded}
        aria-label={expanded ? t.shell.logo.collapse : t.shell.logo.expand}
        onClick={onToggle}
      >
        {content}
      </button>
    )
  }

  return (
    <Link to="/" viewTransition className={styles.logo} aria-label={t.shell.logo.home}>
      {content}
    </Link>
  )
}
