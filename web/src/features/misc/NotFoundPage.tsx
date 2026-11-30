import { House, Search } from 'lucide-react'
import { Link } from 'react-router-dom'
import { Artwork } from '../../components/Artwork'
import { artFor } from '../../lib/library'
import { usePageTitle } from '../../lib/title'
import { t } from '../../i18n'
import styles from './NotFound.module.css'

/**
 * A dead end, played as a film's last frame: lights down, and two ways out. A page
 * that is not there (the route), or a thing that is not (a title, a person): then
 * said by its own words, without the « 404 ».
 */
export function NotFoundPage({ title, text, away }: { title?: string; text?: string; away?: { to: string; label: string } } = {}) {
  usePageTitle(title ?? t.shell.notFound.pageTitle)
  return (
    <div className={styles.page}>
      <span className={styles.art} aria-hidden="true">
        <Artwork spec={artFor('not-found')} className={styles.fill} />
      </span>
      <span className={styles.shade} aria-hidden="true" />
      <div className={styles.body}>
        {!title && (
          <p className={styles.code} aria-hidden="true">
            404
          </p>
        )}
        <h1 className={styles.title}>{title ?? t.shell.notFound.title}</h1>
        <p className={styles.text}>{text ?? t.shell.notFound.text}</p>
        <div className={styles.actions}>
          <Link to="/" viewTransition className={styles.primary}>
            <House size={17} aria-hidden="true" />
            {t.shell.backHome}
          </Link>
          {/* The way back to where the missing thing lived, or the films. */}
          <Link to={away?.to ?? '/films'} viewTransition className={styles.secondary}>
            {!away && <Search size={17} aria-hidden="true" />}
            {away?.label ?? t.shell.browseFilms}
          </Link>
        </div>
      </div>
    </div>
  )
}
