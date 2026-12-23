import { useRef } from 'react'
import type { KeyboardEvent } from 'react'

/**
 * The keys of a radio group drawn by hand (WAI-ARIA): the arrows, Home and End move and choose.
 * Tab stops on the chosen one, or on the first when none is.
 */
export function useRadioKeys<T extends string>(ids: readonly T[], value: string, choose: (id: T) => void) {
  const root = useRef<HTMLDivElement>(null)
  const at = ids.indexOf(value as T)
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const last = ids.length - 1
    const here = Math.max(0, [...(root.current?.querySelectorAll('[role="radio"]') ?? [])].indexOf(e.target as Element))
    const to = { ArrowRight: here === last ? 0 : here + 1, ArrowDown: here === last ? 0 : here + 1, ArrowLeft: here === 0 ? last : here - 1, ArrowUp: here === 0 ? last : here - 1, Home: 0, End: last }[e.key]
    if (to === undefined) return
    e.preventDefault()
    choose(ids[to])
    root.current?.querySelectorAll<HTMLElement>('[role="radio"]')[to]?.focus()
  }
  return { root, onKeyDown, tab: (i: number) => (i === Math.max(0, at) ? 0 : -1) }
}
