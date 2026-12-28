import { useSyncExternalStore } from 'react'

/*
 * What the shell needs to know of the TVs, and no more: the rest (remote.ts
 * and its screens) loads on its own, after the first page.
 */

/** reachable: a TV answers; driving: this tab drives one, something is on there. */
export type RemoteSignal = { reachable: boolean; driving: boolean }

let signal: RemoteSignal = { reachable: false, driving: false }
const listeners = new Set<() => void>()

export function setRemoteSignal(next: RemoteSignal) {
  if (next.reachable === signal.reachable && next.driving === signal.driving) return
  signal = next
  for (const fn of [...listeners]) fn()
}

export const useRemoteSignal = () =>
  useSyncExternalStore(
    (fn) => {
      listeners.add(fn)
      return () => listeners.delete(fn)
    },
    () => signal,
    () => signal,
  )
