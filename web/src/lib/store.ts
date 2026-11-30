import { useSyncExternalStore } from 'react'

/*
 * Small persisted stores shared across pages (and tabs). Stand-ins for the
 * profile API: once it exists, only get/set change, the hooks stay.
 */

export type Store<T> = {
  get: () => T
  set: (next: T | ((prev: T) => T)) => void
  use: () => T
}

export function persisted<T>(key: string, initial: T): Store<T> {
  const listeners = new Set<() => void>()
  let cache: T | undefined

  const read = (): T => {
    if (cache !== undefined) return cache
    try {
      const raw = localStorage.getItem(key)
      const saved = raw ? JSON.parse(raw) : undefined
      // Objects take new defaults for keys saved before they existed; arrays are taken as saved.
      cache = saved === undefined ? initial : Array.isArray(initial) ? (saved as T) : ({ ...initial, ...saved } as T)
    } catch {
      cache = initial
    }
    return cache
  }

  const set: Store<T>['set'] = (next) => {
    cache = typeof next === 'function' ? (next as (p: T) => T)(read()) : next
    localStorage.setItem(key, JSON.stringify(cache))
    listeners.forEach((l) => l())
  }

  const subscribe = (l: () => void) => {
    listeners.add(l)
    const onStorage = (e: StorageEvent) => {
      if (e.key !== key) return
      cache = undefined
      l()
    }
    window.addEventListener('storage', onStorage)
    return () => {
      listeners.delete(l)
      window.removeEventListener('storage', onStorage)
    }
  }

  return { get: read, set, use: () => useSyncExternalStore(subscribe, read) }
}
