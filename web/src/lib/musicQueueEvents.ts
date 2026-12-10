import { RELOAD, resource } from '../api/store'
import { queueApi } from './musicQueue'
import type { Queue } from './musicQueue'

/*
 * `music.queue.changed` on /api/v1/events (ADR 0057): {device_id, version,
 * reason}, without the queue, which is read again. The player watches this
 * resource while the server's queue plays; the last event's reason tells it
 * whether the music left for another device or came to this one.
 */

export type QueueEvent = { device_id?: string; version?: number; reason?: 'started' | 'advanced' | 'edited' | 'settings' | 'transferred' | 'moved_away' }

let told: QueueEvent[] = []

/** The events told since the last call, oldest first: each device's events come to all of the account's. */
export function takeQueueEvents() {
  const evs = told
  told = []
  return evs
}

export const musicQueueResource = resource<[], Queue | undefined>({
  name: 'music.queue',
  fetch: () => queueApi.get(),
  events: {
    'music.queue.changed': (_current, payload) => {
      if (payload) told = [...told.slice(-19), payload as QueueEvent]
      return RELOAD
    },
  },
})
