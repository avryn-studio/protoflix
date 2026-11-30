import { Layers } from 'lucide-react'
import { Link as RouterLink } from 'react-router-dom'
import { t } from '../../i18n'
import type { ApiAlso } from '../../lib/library'
import { titlePath } from '../../lib/routes'
import styles from './Links.module.css'

/**
 * The same work elsewhere (ADR 0050): lists show it once, its page says
 * where else it is, and each place opens its own page.
 */
export function AlsoElsewhere({ also }: { also?: ApiAlso[] }) {
  const tx = t.account.links.also
  if (!also || also.length === 0) return null
  return (
    <p className={styles.also}>
      <Layers size={16} aria-hidden="true" />
      <span>
        {also.map((a, i) => (
          <span key={a.id}>
            {i > 0 && ' · '}
            <RouterLink to={titlePath(a.id)} viewTransition>
              {a.origin ? tx.shared(a.origin.peer_name, a.level ? t.account.links.share.levels[a.level] : '') : tx.here}
            </RouterLink>
          </span>
        ))}
      </span>
    </p>
  )
}
