import { ServerCog } from 'lucide-react'
import { t } from '../../i18n'
import { useServerSession } from '../../lib/serverSession'
import styles from './ServerSessionBanner.module.css'

/**
 * Without a server, the console runs on demo data: say so, so that nothing
 * shown here is mistaken for the real server. With a server, the console
 * is only reachable signed in, with the same account as everywhere else.
 */
export function ServerSessionBanner() {
  const session = useServerSession()
  if (session.state !== 'absent') return null
  return (
    <p className={styles.note}>
      <ServerCog size={15} aria-hidden="true" /> {t.server.banner.demo}
    </p>
  )
}
