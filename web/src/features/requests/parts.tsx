import { Check, CircleX, Clock, PartyPopper } from 'lucide-react'
import type { RequestState } from '../../api/resources/requests'
import { Photo } from '../../components/Photo'
import { artFor } from '../../lib/library'
import styles from './Requests.module.css'
import { words } from './words'

const icon = { pending: Clock, accepted: Check, refused: CircleX, arrived: PartyPopper }

/** Where a request stands: an icon and a word, never the colour alone. */
export function StateChip({ state }: { state: RequestState }) {
  const Icon = icon[state]
  return (
    <span className={styles.chip} data-state={state}>
      <Icon size={13} strokeWidth={2.2} aria-hidden="true" />
      {words().states[state]}
    </span>
  )
}

export function Poster({ title, url }: { title: string; url: string | null }) {
  return (
    <span className={styles.poster}>
      <Photo name={url ?? undefined} kind="poster" sizes="96px" fallback={artFor(title)} className={styles.fill} />
    </span>
  )
}
