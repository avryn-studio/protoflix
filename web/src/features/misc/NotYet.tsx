import { ArrowLeft } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { Link } from 'react-router-dom'
import { t } from '../../i18n'
import styles from './NotYet.module.css'

/** A part of ProtoFlix the server does not provide yet: said plainly, with a way back. */
export function NotYet({ icon: Icon, title, text, hue }: { icon: LucideIcon; title: string; text: string; hue: string }) {
  return (
    <div className={styles.page} style={{ '--hue': hue } as React.CSSProperties}>
      <section className={styles.card} aria-labelledby="not-yet">
        <span className={styles.glow} aria-hidden="true" />
        <span className={styles.mark} aria-hidden="true">
          <Icon size={30} strokeWidth={1.5} />
        </span>
        <h1 id="not-yet">{title}</h1>
        <p>{text}</p>
        <Link to="/" viewTransition className={styles.back}>
          <ArrowLeft size={16} aria-hidden="true" /> {t.shell.backHome}
        </Link>
      </section>
    </div>
  )
}
