import type { ReactNode } from 'react'
import { useId } from 'react'
import styles from './parts.module.css'

/*
 * The settings of the server's sections: a titled group, its rows on one
 * surface, each with what it does on the left and its control on the right.
 */

export function Group({ title, hint, aside, children, plain }: { title: ReactNode; hint?: ReactNode; aside?: ReactNode; children: ReactNode; /** Without the shared surface: what it holds draws its own. */ plain?: boolean }) {
  const head = useId()
  return (
    <section className={styles.section} aria-labelledby={head}>
      <header className={styles.sectionHead}>
        <h2 id={head}>{title}</h2>
        {hint && <p>{hint}</p>}
        {aside && <div className={styles.aside}>{aside}</div>}
      </header>
      {plain ? children : <div className={styles.rows}>{children}</div>}
    </section>
  )
}

/** One setting. `asLabel`: its text names the control beside it (a switch) and may be clicked. */
export function Row({ title, hint, children, asLabel, error, below }: { title?: ReactNode; hint?: ReactNode; children?: ReactNode; asLabel?: boolean; error?: string; below?: ReactNode }) {
  const Box = asLabel ? 'label' : 'div' // i18n-ignore: elements
  const Hold = asLabel ? 'span' : 'div' // i18n-ignore: elements
  return (
    <div className={styles.row}>
      <Box className={styles.setting}>
        {(title || hint) && (
          <Hold className={styles.what}>
            {title && <b>{title}</b>}
            {hint && <small>{hint}</small>}
          </Hold>
        )}
        {children && <Hold className={styles.control}>{children}</Hold>}
      </Box>
      {below}
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
    </div>
  )
}
