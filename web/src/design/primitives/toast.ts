import { useSyncExternalStore } from 'react'

/*
 * Short notices at the bottom of the screen (frontend.md §3.7): "Retiré de
 * votre liste — Annuler". One at a time; a new one replaces the current
 * one. Shown by <Toaster /> in the shell, read by screen readers (status).
 */

export type ToastItem = { id: number; text: string; action?: { label: string; run: () => void }; ms: number }

let current: ToastItem | null = null
let timer: ReturnType<typeof setTimeout> | undefined
let seq = 0
const listeners = new Set<() => void>()
const emit = () => listeners.forEach((l) => l())

export function toast(text: string, opts: { action?: ToastItem['action']; ms?: number } = {}) {
  clearTimeout(timer)
  current = { id: ++seq, text, action: opts.action, ms: opts.ms ?? (opts.action ? 6000 : 3200) }
  timer = setTimeout(dismissToast, current.ms)
  emit()
}

export function dismissToast() {
  clearTimeout(timer)
  current = null
  emit()
}

export function useToast(): ToastItem | null {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => current,
    () => null,
  )
}
