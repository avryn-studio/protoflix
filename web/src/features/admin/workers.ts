import { api } from '../../lib/api'
import type { components, paths } from '../../api/schema'
import { invalidate, resource } from '../../api/store'

/*
 * Gestion › Serveur › Workers distants (ADR 0020, V2 lot 4): what the page
 * reads and the two things it does, kept apart so they can be tested.
 */

export type Worker = components['schemas']['Worker']
export type Workers = paths['/api/v1/admin/workers']['get']['responses']['200']['content']['application/json']
export type Enrolled = paths['/api/v1/admin/workers']['post']['responses']['201']['content']['application/json']

/** The enrolled workers, oldest first, and whether the internal API listens; read again every 30 s while shown. */
export const workersResource = resource<[], Workers>({
  name: 'workers',
  fetch: (_, signal) => api<Workers>('/api/v1/admin/workers', { signal }), // i18n-ignore: API path
  fresh: 15_000,
  poll: 30_000,
})

export const workersApi = {
  /** Enrolls a worker: its token comes with this answer and never again. */
  enroll: (name: string) => api<Enrolled>('/api/v1/admin/workers', { method: 'POST', body: { name } }).finally(() => invalidate(workersResource)), // i18n-ignore: API path
  /** Its token is refused from the next request; what it held goes back to the queue. */
  revoke: (id: string) => api<void>(`/api/v1/admin/workers/${encodeURIComponent(id)}`, { method: 'DELETE' }).finally(() => invalidate(workersResource)), // i18n-ignore: API path
}
