import { useEffect, useRef } from 'react'
import { reviewResource } from '../../api/resources/admin'
import { downloadsResource } from '../../api/resources/downloads'
import { invalidate, useResource } from '../../api/store'
import { Dialog } from '../../design/primitives/Dialog'
import { Skeleton } from '../../design/primitives/Skeleton'
import { t } from '../../i18n'
import { Entry } from '../admin/IdentifyPage'
import pageStyles from '../admin/IdentifyPage.module.css'
import styles from './Downloads.module.css'

/*
 * A download whose work the server did not surely recognise (ADR 0048, the
 * review queue of lot F6): the same choice as /admin/identifier, for that
 * work only, from its card. It closes once the work is identified or left.
 */
export function IdentifyDialog({ itemId, title, onClose }: { itemId: string; title: string; onClose: () => void }) {
  const snap = useResource(reviewResource)
  const entry = snap.data?.find((e) => e.item.id === itemId)
  const seen = useRef(false)
  const tx = t.downloads.card

  // Read again on opening: the queue may predate this download.
  useEffect(() => invalidate(reviewResource), [])
  useEffect(() => {
    if (entry) seen.current = true
    else if (seen.current) {
      // Decided: the card no longer asks.
      invalidate(downloadsResource)
      onClose()
    }
  }, [entry, onClose])

  return (
    <Dialog label={tx.identifyTitle(title)} onClose={onClose} size="wide">
      <div className={styles.identifyDialog}>
        {entry ? (
          <ol className={pageStyles.list}>
            <Entry entry={entry} order={0} />
          </ol>
        ) : !snap.data && snap.status !== 'error' ? (
          <div aria-busy="true" aria-label={tx.identifyLoading}>
            <Skeleton shape="card" width="100%" />
          </div>
        ) : (
          <p className={styles.identifyNote}>{tx.identifyGone}</p>
        )}
      </div>
    </Dialog>
  )
}
