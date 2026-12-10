import { useEffect, useState } from 'react'
import { queueApi } from './musicQueue'
import type { DeviceQueue } from './musicQueue'

/**
 * The account's queues on its devices, read once while `on` (lot 5): for
 * « Reprendre la musique » and « Écouter sur… ». Empty on a server that keeps
 * no queue, or when the read fails: nothing is offered then.
 */
export function useDeviceQueues(on: boolean): DeviceQueue[] {
  const [items, setItems] = useState<DeviceQueue[]>([])
  useEffect(() => {
    if (!on) return
    const run = { on: true }
    void queueApi
      .keeps()
      .then((ok) => (ok ? queueApi.queues() : []))
      .then((found) => run.on && setItems(found))
      .catch(() => {})
    return () => {
      run.on = false
    }
  }, [on])
  return on ? items : []
}
