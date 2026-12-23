import { t } from '../../../i18n'
import type { Link } from '../../../lib/federation'
import { healthOf } from './linkData'

/** A link's state in two words, for its row and its page. */
export function stateWords(l: Link): string {
  const states = t.server.links.list.state
  const h = healthOf(l)
  if (h === 'revoked') return states.revoked_by_peer
  if (h === 'suspended') return states.suspended
  return h === 'ok' ? states.active : t.server.area.linkPage.silent
}
