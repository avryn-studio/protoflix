import { useEffect } from 'react'

const REST = 10 * 60_000

/** The screen stays on while one reads: ten minutes on the same page, and it may sleep. */
export function useAwake(sign: unknown, always: boolean) {
  useEffect(() => {
    let lock: WakeLockSentinel | null = null
    let over = false
    const drop = () => void lock?.release().catch(() => {})
    const take = async () => {
      if (over || document.visibilityState !== 'visible' || !('wakeLock' in navigator)) return
      try {
        lock = await navigator.wakeLock.request('screen')
        if (over) drop()
      } catch {
        // refused (battery saver, plain http): the device keeps its habits
      }
    }
    void take()
    document.addEventListener('visibilitychange', take)
    const stop = () => {
      over = true
      document.removeEventListener('visibilitychange', take)
      drop()
    }
    const timer = always ? undefined : setTimeout(stop, REST)
    return () => {
      clearTimeout(timer)
      stop()
    }
  }, [sign, always])
}
