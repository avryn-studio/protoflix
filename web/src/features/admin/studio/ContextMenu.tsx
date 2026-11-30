import { useEffect, useRef } from 'react'
import type { ComponentType, KeyboardEvent } from 'react'
import type { LucideProps } from 'lucide-react'
import { Floating } from './Floating'
import styles from './ContextMenu.module.css'

/*
 * The right-click menu: on the canvas, a card or a pin. Each line says its
 * action and its shortcut; arrows move, Enter acts, Escape or a press elsewhere
 * closes and gives the focus back.
 */

export type MenuItem =
  | { label: string; icon?: ComponentType<LucideProps>; keys?: string; danger?: boolean; disabled?: boolean; onSelect: () => void }
  | 'separator'

type Props = { at: { x: number; y: number }; items: MenuItem[]; label: string; onClose: () => void }

export function ContextMenu({ at, items, label, onClose }: Props) {
  const root = useRef<HTMLDivElement>(null)
  const back = useRef<Element | null>(null)

  useEffect(() => {
    back.current = document.activeElement
    const first = setTimeout(() => root.current?.querySelector<HTMLElement>('[role="menuitem"]:not([aria-disabled="true"])')?.focus(), 0)
    const down = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) onClose()
    }
    const away = () => onClose()
    document.addEventListener('pointerdown', down, true)
    window.addEventListener('blur', away)
    window.addEventListener('resize', away)
    return () => {
      clearTimeout(first)
      document.removeEventListener('pointerdown', down, true)
      window.removeEventListener('blur', away)
      window.removeEventListener('resize', away)
      if (back.current instanceof HTMLElement && document.contains(back.current)) back.current.focus({ preventScroll: true })
    }
  }, [onClose])

  const onKey = (e: KeyboardEvent) => {
    const all = [...(root.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([aria-disabled="true"])') ?? [])]
    const i = all.indexOf(document.activeElement as HTMLElement)
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      all[(i + (e.key === 'ArrowDown' ? 1 : all.length - 1)) % all.length]?.focus()
    } else if (e.key === 'Home' || e.key === 'End') {
      e.preventDefault()
      all[e.key === 'Home' ? 0 : all.length - 1]?.focus()
    } else if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault()
      onClose()
    }
  }

  return (
    <Floating anchor={at} side="right" gap={2} kind="menu" interactive>
      <div ref={root} role="menu" aria-label={label} className={styles.menu} onKeyDown={onKey} onContextMenu={(e) => e.preventDefault()}>
        {items.map((it, i) =>
          it === 'separator' ? (
            <div key={i} role="separator" className={styles.separator} />
          ) : (
            <button
              key={i}
              type="button"
              role="menuitem"
              className={styles.item}
              data-danger={it.danger || undefined}
              aria-disabled={it.disabled || undefined}
              aria-keyshortcuts={it.keys}
              /* i18n-ignore: CSS values */
              style={{ ['--i' as string]: i }}
              onClick={() => {
                if (it.disabled) return
                onClose()
                it.onSelect()
              }}
            >
              <span className={styles.icon} aria-hidden="true">
                {it.icon && <it.icon size={15} />}
              </span>
              <span className={styles.label}>{it.label}</span>
              {it.keys && <kbd className={styles.keys}>{it.keys}</kbd>}
            </button>
          ),
        )}
      </div>
    </Floating>
  )
}
