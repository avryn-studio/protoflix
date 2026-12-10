import { t } from '../../i18n'
import { ApiError } from '../../lib/api'

/** The text of a refusal about links (ADR 0050), in the person's words when it is a known one. */
export function linkError(e: unknown): string {
  const tx = t.account.links.errors
  if (e instanceof ApiError) {
    const known: Record<string, string> = {
      insecure_address: tx.insecure,
      peer_unreachable: tx.unreachable,
      peer_local_only: tx.localOnly,
      punch_failed: tx.punchFailed,
      peer_outdated: tx.outdated,
      meet_off: tx.meetOff,
      invite_unusable: tx.used,
      bad_invitation_code: tx.bad,
      federation_copy_denied: t.account.links.copy.refused,
      clock_skew: tx.clock,
      no_room: tx.noRoom,
      forbidden_address: tx.forbiddenAddress,
      offline_linked_as_is: tx.asIs,
      catalog_changed: tx.changed,
      replayed: tx.changed,
      transcode_not_allowed: tx.noTranscode,
      too_many_streams: tx.tooMany,
      link_suspended: tx.suspended,
      peer_unknown: tx.unknown,
      not_shared: tx.notShared,
      shared_by_link: tx.sharedByLink,
    }
    return known[e.code ?? ''] ?? e.message
  }
  return String(e)
}
