import { useEffect, useRef, useState } from 'react'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import type { Catalog, Module } from '../../lib/catalog'
import type { FlowStart } from './ModuleFlow'

export type Open = (id: string, start: FlowStart) => void

/** Switching off goes straight through, unless other modules depend on this one. */
export function useToggle(m: Module, catalog: Catalog, flow: Open) {
  const [busy, setBusy] = useState(false)
  const on = m.state !== 'disabled'
  const toggle = () => {
    if (!on) return flow(m.id, 'enable')
    if ((m.required_by ?? []).length) return flow(m.id, 'disable')
    setBusy(true)
    catalog
      .enable(m.id, false)
      .then(() => {
        const td = t.server.modules.done
        // It was on with the admin's yes: back on as it was, without the flow again.
        toast(td.off(m.name), { action: { label: td.undo, run: () => void catalog.enable(m.id, true).catch(() => {}) } })
      })
      .catch(() => {})
      .finally(() => setBusy(false))
  }
  return { on, busy, toggle }
}

/**
 * The detail beside a list grows with the page: choosing an item far down
 * the list would leave its top out of view. Brought back, only then.
 */
export function useReveal(key: string | undefined) {
  const ref = useRef<HTMLDivElement>(null)
  const first = useRef(true)
  useEffect(() => {
    if (first.current) {
      first.current = false
      return
    }
    const el = ref.current
    if (el && el.getBoundingClientRect().top < 0) el.scrollIntoView({ block: 'start', behavior: 'smooth' })
  }, [key])
  return ref
}
