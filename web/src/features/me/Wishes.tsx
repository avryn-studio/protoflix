import { Heart, X } from 'lucide-react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { wishesApi, wishesResource } from '../../api/resources/catalog'
import type { Wish } from '../../api/resources/catalog'
import { errorText } from '../../api/errors'
import { invalidate, useResource } from '../../api/store'
import { Photo } from '../../components/Photo'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { artFor } from '../../lib/library'
import { titlePath } from '../../lib/routes'
import { sagaPath } from '../credits/paths'
import styles from './Wishes.module.css'

/*
 * The films the account would like and does not have yet (V2), kept from a
 * saga's missing works: those arrived since lead to their page.
 */
export function Wishes() {
  const wishes = useResource(wishesResource)
  const list = wishes.data ?? []
  if (list.length === 0) return null
  const tw = t.account.wishes
  const remove = async (w: Wish) => {
    try {
      await wishesApi.remove(w.id)
      invalidate(wishesResource)
      toast(tw.removed(w.title))
    } catch (e) {
      toast(errorText(e, 'general'))
    }
  }
  return (
    <section className={styles.wishes} aria-labelledby="my-wishes">
      <h2 id="my-wishes" className={styles.title}>
        <Heart size={18} aria-hidden="true" />
        {tw.title}
      </h2>
      <p className={styles.sub}>{tw.sub}</p>
      <ul className={styles.list}>
        {list.map((w, i) => (
          <li key={w.id} className={styles.wish} style={{ '--i': Math.min(i, 12) } as CSSProperties} data-arrived={!!w.item_id || undefined}>
            <Link to={w.item_id ? titlePath(w.item_id) : w.collection_id ? sagaPath(w.collection_id) : '#'} viewTransition className={styles.frame} aria-label={[w.title, w.year ?? '', w.item_id ? tw.arrived : tw.waiting].filter(Boolean).join(', ')}>
              {/* i18n-ignore: CSS sizes */}
              <Photo name={w.poster_url ?? undefined} kind="poster" sizes="140px" fallback={artFor(w.title)} absent="veil" className={styles.art} />
              <span className={styles.text} aria-hidden="true">
                <b>{w.title}</b>
                <small>{[w.year ?? '', w.item_id ? tw.arrived : tw.waiting].filter(Boolean).join(' · ')}</small>
              </span>
            </Link>
            <IconButton size="sm" variant="tone" label={tw.remove(w.title)} className={styles.remove} onClick={() => void remove(w)}>
              <X size={14} aria-hidden="true" />
            </IconButton>
          </li>
        ))}
      </ul>
    </section>
  )
}
