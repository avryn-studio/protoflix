import type { components, paths } from '../../api/schema'
import { invalidate, resource } from '../../api/store'
import { t } from '../../i18n'
import { api, ApiError } from '../../lib/api'

/*
 * Gestion › Serveur › Notifications ailleurs (ADR 0034): Discord, Telegram,
 * ntfy and signed webhooks. An address or a token goes to the server and never
 * comes back; only a webhook's signing secret is given, once.
 */

export type Destination = components['schemas']['NotificationDestination']
export type DestinationKind = Destination['kind']
export type DestinationInput = components['schemas']['NotificationDestinationInput']
export type DestinationAnswer = components['schemas']['NotificationDestinationAnswer']
type List = paths['/api/v1/admin/notification-destinations']['get']['responses']['200']['content']['application/json']
type Trial = paths['/api/v1/admin/notification-destinations/{destinationId}/test']['post']['responses']['200']['content']['application/json']

const base = '/api/v1/admin/notification-destinations' // i18n-ignore: API path
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

/** Every destination, and the kinds of events that may be chosen; read again every 30 s while shown. */
export const destinationsResource = resource<[], List>({
  name: 'notification-destinations',
  fetch: (_, signal) => api<List>(base, { signal }),
  fresh: 15_000,
  poll: 30_000,
})

const changed = () => invalidate(destinationsResource)

export const destinationsApi = {
  add: (body: DestinationInput) => api<DestinationAnswer>(base, { method: 'POST', body }).finally(changed),
  change: (id: string, body: DestinationInput) => api<DestinationAnswer>(one(id), { method: 'PATCH', body }).finally(changed),
  remove: (id: string) => api<void>(one(id), { method: 'DELETE' }).finally(changed),
  /** One message now: why it did not arrive, or '' when it did. */
  test: (id: string) => api<Trial>(`${one(id)}/test`, { method: 'POST' }).then((r) => r.error).finally(changed),
}

export type FormField = 'name' | 'url' | 'token' | 'chat' | 'events' | 'form'

const fieldOf: Record<string, FormField> = {
  destination_name_invalid: 'name',
  destination_url_invalid: 'url',
  destination_url_needs_https: 'url',
  destination_token_invalid: 'token',
  destination_chat_invalid: 'chat',
  destination_events_invalid: 'events',
  destination_limit: 'form',
  destination_changed: 'form',
}

/** Where a refusal goes in the form, and its words; null: not one of this page's. */
export function refusalOf(e: unknown, kind: DestinationKind): { field: FormField; text: string } | null {
  if (!(e instanceof ApiError) || !fieldOf[e.code]) return null
  const tr = t.server.outside.refusals
  const text = e.code === 'destination_url_invalid' ? tr.url[kind] : (tr.others[e.code] ?? tr.url[kind])
  return { field: fieldOf[e.code], text }
}

/** Why a message did not arrive, said for a person. */
export const reasonText = (code: string) => t.server.outside.reasons[code] ?? t.server.outside.reasonOther(code)
