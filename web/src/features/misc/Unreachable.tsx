import { RotateCw } from 'lucide-react'
import { useEffect } from 'react'
import { Artwork } from '../../components/Artwork'
import { artFor } from '../../lib/library'
import { refreshServerSession } from '../../lib/serverSession'
import { usePageTitle } from '../../lib/title'
import { t } from '../../i18n'
import styles from './NotFound.module.css'

/**
 * No ProtoFlix server answers, in a build without the demo: said plainly,
 * with a way to try again, rather than synthetic data. It also asks again by
 * itself: a server that is starting,
 * restarting after an update, or a network coming back, brings the page back.
 */
const RETRY_MS = 5000

export function Unreachable() {
  usePageTitle(t.shell.unreachable.title)
  useEffect(() => {
    const again = () => void refreshServerSession()
    const timer = window.setInterval(again, RETRY_MS)
    window.addEventListener('online', again)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener('online', again)
    }
  }, [])
  return (
    <div className={styles.page} role="alert">
      <span className={styles.art} aria-hidden="true">
        <Artwork spec={artFor('error-page')} className={styles.fill} />
      </span>
      <span className={styles.shade} aria-hidden="true" />
      <div className={styles.body}>
        <h1 className={styles.title}>{t.shell.unreachable.title}</h1>
        <p className={styles.text}>{t.shell.unreachable.text}</p>
        <p className={styles.text}>{t.shell.unreachable.auto}</p>
        <div className={styles.actions}>
          <button className={styles.primary} onClick={() => void refreshServerSession()}>
            <RotateCw size={17} aria-hidden="true" />
            {t.common.retry}
          </button>
        </div>
      </div>
    </div>
  )
}
