import { House, RotateCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useRouteError } from 'react-router-dom'
import { Artwork } from '../../components/Artwork'
import { reportClientError } from '../../lib/clientErrors'
import { ApiError } from '../../lib/api'
import { artFor } from '../../lib/library'
import { usePageTitle } from '../../lib/title'
import { t } from '../../i18n'
import styles from './NotFound.module.css'

/**
 * A page broke while rendering: said plainly, with a way out, instead of a
 * blank screen. The detail is there for whoever reports it.
 */
export function ErrorPage() {
  const error = useRouteError()
  const [open, setOpen] = useState(false)
  // A page that could not draw: an error of the app, for the server's log (not a refusal the server answered).
  useEffect(() => {
    if (!(error instanceof ApiError)) reportClientError(error, true)
  }, [error])
  usePageTitle(t.common.error)
  const detail = error instanceof ApiError ? `${error.code} (${error.status})` : error instanceof Error ? error.message : String(error ?? '')
  return (
    <div className={styles.page} role="alert">
      <span className={styles.art} aria-hidden="true">
        <Artwork spec={artFor('error-page')} className={styles.fill} />
      </span>
      <span className={styles.shade} aria-hidden="true" />
      <div className={styles.body}>
        <h1 className={styles.title}>{t.shell.error.title}</h1>
        <p className={styles.text}>{t.shell.error.text}</p>
        <div className={styles.actions}>
          <button className={styles.primary} onClick={() => window.location.reload()}>
            <RotateCw size={17} aria-hidden="true" />
            {t.shell.error.reload}
          </button>
          <Link to="/" className={styles.secondary} reloadDocument>
            <House size={17} aria-hidden="true" />
            {t.shell.backHome}
          </Link>
        </div>
        {detail && (
          <p className={styles.detail}>
            <button className={styles.detailToggle} onClick={() => setOpen((o) => !o)} aria-expanded={open}>
              {open ? t.shell.error.hideDetail : t.shell.error.showDetail}
            </button>
            {open && <code>{detail}</code>}
          </p>
        )}
      </div>
    </div>
  )
}
