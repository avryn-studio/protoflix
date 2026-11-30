import { ArrowRight, ArrowRightLeft, Clapperboard, FolderPlus } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useServerSession } from '../../lib/serverSession'
import { t } from '../../i18n'
import styles from './EmptyHome.module.css'

/** The home of a server with nothing to watch yet: where to start, for whom. */
export function EmptyHome() {
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  return (
    <div className={styles.page}>
      <span className={styles.glow} aria-hidden="true" />
      <section className={styles.card} aria-labelledby="empty-home">
        <span className={styles.mark} aria-hidden="true">
          <Clapperboard size={34} strokeWidth={1.5} />
        </span>
        <h1 id="empty-home">{admin ? t.catalog.home.empty.adminTitle : t.catalog.home.empty.viewerTitle}</h1>
        <p>
          {admin
            ? t.catalog.home.empty.adminText
            : t.catalog.home.empty.viewerText}
        </p>
        {admin && (
          <Link to="/admin/bibliotheques" viewTransition className={styles.cta}>
            <FolderPlus size={19} aria-hidden="true" /> {t.catalog.addLibrary} <ArrowRight size={17} aria-hidden="true" />
          </Link>
        )}
        {admin && (
          <Link to="/admin/migration" viewTransition className={styles.migrate}>
            <ArrowRightLeft size={16} aria-hidden="true" /> {t.catalog.home.empty.migrate}
          </Link>
        )}
      </section>
    </div>
  )
}
