import { Layers } from 'lucide-react'
import { useState } from 'react'
import { Link as RouterLink } from 'react-router-dom'
import { browseResource } from '../../api/resources/catalog'
import { errorText } from '../../api/errors'
import { invalidate } from '../../api/store'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { api } from '../../lib/api'
import { titleResource } from '../../lib/library'
import type { ApiAlso, ApiCardChoice } from '../../lib/library'
import { titlePath } from '../../lib/routes'
import styles from './Links.module.css'

/**
 * The same work elsewhere (ADR 0050): lists show it once, its page says
 * where else it is, and each place opens its own page. A film held twice
 * here: an administrator chooses the copy the lists show (V2).
 */
export function AlsoElsewhere({ itemId, also, card }: { itemId?: string; also?: ApiAlso[]; card?: ApiCardChoice }) {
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
        {itemId && card && <CardChoice itemId={itemId} card={card} />}
      </span>
    </p>
  )
}

/** « Cette copie s'affiche dans les listes » / « Afficher cette copie », and back to automatic. */
function CardChoice({ itemId, card }: { itemId: string; card: ApiCardChoice }) {
  const tc = t.account.links.also.card
  const [busy, setBusy] = useState(false)
  const act = async (auto: boolean) => {
    setBusy(true)
    try {
      // i18n-ignore: API path
      await api<void>(`/api/v1/admin/items/${encodeURIComponent(itemId)}/card`, { method: auto ? 'DELETE' : 'PUT' })
      invalidate(titleResource)
      invalidate(browseResource)
      toast(auto ? tc.autoDone : tc.chosenDone)
    } catch (e) {
      toast(errorText(e, 'general'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <span className={styles.card}>
      {card.shown ? (card.chosen ? tc.shownChosen : tc.shownAuto) : tc.hidden}
      {!card.shown && (
        <button type="button" className={styles.cardAction} disabled={busy} onClick={() => void act(false)}>
          {tc.choose}
        </button>
      )}
      {card.chosen && (
        <button type="button" className={styles.cardAction} disabled={busy} onClick={() => void act(true)}>
          {tc.auto}
        </button>
      )}
    </span>
  )
}
