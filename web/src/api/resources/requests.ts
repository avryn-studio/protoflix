import { api } from '../../lib/api'
import type { components } from '../schema'
import { resource } from '../store'

/*
 * « Demandes » (ADR 0071): what this account asked for, and for the
 * administrators what everyone asks. Read only while the module is on.
 */

type S = components['schemas']
export type TitleRequest = S['TitleRequest']
export type RequestState = S['TitleRequestState']
export type AdminTitleRequest = S['AdminTitleRequest']
export type RequestTitle = S['RequestTitle']
export type RequestTitleDetail = S['RequestTitleDetail']

export type MyRequests = { items: TitleRequest[]; waiting: number; waiting_max: number | null }

const changes = { 'requests.changed': 'signal', 'catalog.changed': 'signal' } as const

export const myRequestsResource = resource<[], MyRequests>({
  name: 'me.requests',
  fetch: (_, signal) => api<MyRequests>('/api/v1/me/requests', { signal }),
  fresh: 30_000,
  events: changes,
})

/** What the source of films and series knows for these words, with what is here or asked already. */
export const requestSearchResource = resource<[string], RequestTitle[]>({
  name: 'me.requests.search',
  // i18n-ignore: API path
  fetch: async ([q], signal) => (await api<{ items: RequestTitle[] }>(`/api/v1/me/requests/search?q=${encodeURIComponent(q)}`, { signal })).items,
  fresh: 60_000,
  events: { 'requests.changed': 'signal' },
})

export const requestTitleResource = resource<[string], RequestTitleDetail>({
  name: 'me.requests.title',
  fetch: ([id], signal) => api<RequestTitleDetail>(`/api/v1/me/requests/titles/${encodeURIComponent(id)}`, { signal }),
  fresh: 60_000,
})

export const adminRequestsResource = resource<[], AdminTitleRequest[]>({
  name: 'admin.requests',
  fetch: async (_, signal) => (await api<{ items: AdminTitleRequest[] }>('/api/v1/admin/requests', { signal })).items,
  fresh: 30_000,
  events: changes,
})

export const requestsApi = {
  ask: (body: { title_id: string; season?: number; note?: string }) => api<TitleRequest>('/api/v1/me/requests', { method: 'POST', body }),
  withdraw: (askId: string) => api<void>(`/api/v1/me/requests/${encodeURIComponent(askId)}`, { method: 'DELETE' }),
  decide: (id: string, state: 'accepted' | 'refused', reason = '') =>
    api<AdminTitleRequest>(`/api/v1/admin/requests/${encodeURIComponent(id)}`, { method: 'PATCH', body: { state, reason } }),
}
