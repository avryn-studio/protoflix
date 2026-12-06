import { transcodePlacementResource, transcodePolicyResource, transcodeSettingsResource } from '../../api/resources/admin'
import { invalidate } from '../../api/store'

/** The power mode and the older settings' routes read the same setting (ADR 0062): each change refreshes them all. */
export function refreshTranscoding() {
  invalidate(transcodePolicyResource)
  invalidate(transcodeSettingsResource)
  invalidate(transcodePlacementResource)
}
