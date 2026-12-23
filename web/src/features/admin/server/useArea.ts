import { serverReportResource, transcodePolicyResource, transcodeSettingsResource } from '../../../api/resources/admin'
import { useResource, useResourceIf } from '../../../api/store'
import type { Snapshot } from '../../../api/store'
import { useActiveModules } from '../../../lib/catalog'
import { qualityResource } from '../../quality/quality'
import { backupResource } from '../backup'
import { recentErrorsResource } from '../errorReports'
import { guardianResource } from '../guardian'
import { linksResource } from '../links/linkData'
import { destinationsResource } from '../notificationDestinations'
import { destinationAttention, updateAttention } from '../overview'
import { useUpdates } from '../updates'
import { workersResource } from '../workers'
import { attentions } from './areaState'
import type { AreaData, Attention } from './areaState'
import type { Report } from './report'
import { inside } from './sections'
import type { MapId } from './sections'

const withoutQuality: readonly MapId[] = inside.filter((id) => id !== 'quality')

const read = <T,>(s: Pick<Snapshot<T>, 'data' | 'status'>): T | null | undefined => s.data ?? (s.status === 'error' ? null : undefined)

/** `inside`: the machine's own sections; quality control only while its module is on (ADR 0072). */
export type Area = { data: AreaData; todo: Attention[]; reading: boolean; inside: readonly MapId[] }

/** Everything the server's sections say of themselves, read together and kept up to date. */
export function useArea(): Area {
  const qualityOn = useActiveModules().has('library.quality') // i18n-ignore: module id
  const updates = useUpdates()
  const places = read(useResource(destinationsResource))
  const data: AreaData = {
    report: read(useResource(serverReportResource)) as Report | null | undefined,
    settings: read(useResource(transcodeSettingsResource)),
    policy: read(useResource(transcodePolicyResource)),
    guardian: read(useResource(guardianResource)),
    quality: read(useResourceIf(qualityOn, qualityResource)),
    updates: updates.state === 'ok' ? updates.data : updates.state === 'loading' ? undefined : null,
    errors: read(useResource(recentErrorsResource, '')),
    links: read(useResource(linksResource)),
    backup: read(useResource(backupResource)),
    destinations: places && places.destinations,
    workers: read(useResource(workersResource)),
  }
  const more = [...destinationAttention(data.destinations ?? []), ...(data.updates ? updateAttention(data.updates) : [])]
  const todo: Attention[] = [
    ...attentions(data),
    ...more.map((a) => ({ id: a.id, icon: a.icon, tone: a.tone, title: a.title, detail: a.detail, to: 'to' in a.action ? a.action.to : '' })),
  ]
  // The verdict waits for what could change it: the machine, the disks, the copies, the links.
  const reading = [data.report, data.guardian, data.backup, data.links].some((d) => d === undefined)
  return { data, todo, reading, inside: qualityOn ? inside : withoutQuality }
}
