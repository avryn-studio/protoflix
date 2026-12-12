import { useEffect, useId, useRef, useState } from 'react'
import type { KeyboardEvent, ReactNode, RefObject } from 'react'
import { AlertTriangle, Check as CheckIcon, ChevronDown } from 'lucide-react'
import { t } from '../../../i18n'
import type { Check } from './api'
import { Floating } from './Floating'
import type { Anchor } from './Floating'
import type { Problem } from './problems'
import styles from './Toolbar.module.css'

/*
 * The editor's header pieces: the check's state as a pill that lists what is
 * wrong and leads to it, the saving state, and the « Publier » menu. The header
 * keeps one main action; the rest waits in the menu.
 */

/** Closes a bubble on Escape and on a press outside it (and outside its layer, drawn elsewhere in the page). */
function useDismiss(root: RefObject<HTMLElement | null>, open: boolean, close: () => void, layer?: RefObject<HTMLElement | null>) {
  useEffect(() => {
    if (!open) return
    const down = (e: PointerEvent) => {
      if (root.current && !root.current.contains(e.target as Node) && !layer?.current?.contains(e.target as Node)) close()
    }
    const key = (e: globalThis.KeyboardEvent) => {
      if (e.key === 'Escape') close()
    }
    document.addEventListener('pointerdown', down)
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('pointerdown', down)
      document.removeEventListener('keydown', key)
    }
  }, [root, open, close, layer])
}

export function CheckPill({
  check,
  problems,
  onGo,
  nameOf,
}: {
  check: Check | null
  problems: Problem[]
  onGo: (p: Problem) => void
  /** A card's title, to name it rather than give its id. */
  nameOf: (p: Problem) => string
}) {
  const ts = t.server.studio.state
  const root = useRef<HTMLDivElement>(null)
  const layer = useRef<HTMLDivElement>(null)
  // The list is drawn above the page: the header cuts what passes its edges.
  const [at, setAt] = useState<Anchor | null>(null)
  const open = at !== null
  const list = useId()
  useDismiss(root, open, () => setAt(null), layer)
  if (!check) {
    return (
      <span className={styles.pill} data-state="waiting" role="status">
        {ts.waiting}
      </span>
    )
  }
  if (!problems.length) {
    return (
      <span className={styles.pill} data-state="ok" role="status">
        <CheckIcon size={14} aria-hidden="true" />
        {ts.ok(check.analysis?.nodes ?? 0)}
      </span>
    )
  }
  return (
    <div className={styles.anchor} ref={root}>
      <button type="button" className={styles.pill} data-state="problem" aria-expanded={open} aria-controls={list}
        onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect()
          setAt(open ? null : { x: r.left, y: r.top, w: r.width, h: r.height })
        }}
      >
        <AlertTriangle size={14} aria-hidden="true" />
        {ts.problems(problems.length)}
        <ChevronDown size={14} aria-hidden="true" />
      </button>
      {at && (
        <Floating anchor={at} side="below" kind="menu" interactive className={styles.bubble} id={list} role="region" label={ts.listTitle}>
          <div ref={layer}>
            <p className={styles.bubbleTitle}>{ts.listTitle}</p>
            <ul className={styles.problems}>
              {problems.map((p, i) => (
                <li key={i}>
                  <span className={styles.why}>{p.why.text}</span>
                  {p.why.fix && <span className={styles.fix}>{p.why.fix}</span>}
                  {(p.node || p.tab || p.screen) && (
                    <button
                      type="button"
                      className={styles.go}
                      onClick={() => {
                        setAt(null)
                        onGo(p)
                      }}
                    >
                      {p.node ? ts.showCard(nameOf(p)) : p.screen ? t.server.studio.designer.problem : p.field ? ts.fillField : ts.openModule}
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </div>
        </Floating>
      )}
    </div>
  )
}

export function SaveState({ state, at, locale }: { state: 'saved' | 'dirty' | 'saving' | 'error'; at: Date | null; locale: string }) {
  const ts = t.server.studio
  const time = at ? at.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' }) : ''
  return (
    <span className={styles.saved} data-state={state} aria-live="polite" title={state === 'saved' && time ? ts.savedAt(time) : ts.saved[state]}>
      <span className={state === 'saving' ? `${styles.dot} ${styles.pulse}` : styles.dot} aria-hidden="true" />
      <span className={styles.savedText}>{ts.saved[state]}</span>
    </span>
  )
}

type Item = { label: string; hint?: string; disabled?: boolean; onSelect?: () => void; href?: string; download?: boolean }

/** A menu button: arrows move between items, Escape closes and gives the focus back. */
export function MenuButton({ label, icon, items, iconOnly }: { label: string; icon?: ReactNode; items: Item[]; iconOnly?: boolean }) {
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  const menu = useId()
  const close = () => {
    setOpen(false)
    button.current?.focus()
  }
  useDismiss(root, open, () => setOpen(false))
  useEffect(() => {
    if (open) root.current?.querySelector<HTMLElement>('[role="menuitem"]:not([aria-disabled="true"])')?.focus()
  }, [open])
  const onKey = (e: KeyboardEvent) => {
    const all = [...(root.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([aria-disabled="true"])') ?? [])]
    const i = all.indexOf(document.activeElement as HTMLElement)
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      all[(i + (e.key === 'ArrowDown' ? 1 : all.length - 1)) % all.length]?.focus()
    } else if (e.key === 'Escape') {
      e.preventDefault()
      close()
    } else if (e.key === 'Tab') setOpen(false)
  }
  return (
    <div className={styles.anchor} ref={root}>
      <button
        ref={button}
        type="button"
        className={iconOnly ? `${styles.menuButton} ${styles.iconOnly}` : styles.menuButton}
        aria-label={iconOnly ? label : undefined}
        title={iconOnly ? label : undefined}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={menu}
        onClick={() => setOpen(!open)}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') {
            e.preventDefault()
            setOpen(true)
          }
        }}
      >
        {icon}
        {!iconOnly && label}
        {!iconOnly && <ChevronDown size={14} aria-hidden="true" />}
      </button>
      {open && (
        <div className={`${styles.menu} ${styles.popIn}`} id={menu} role="menu" aria-label={label} onKeyDown={onKey}>
          {items.map((it) =>
            it.href && !it.disabled ? (
              <a key={it.label} role="menuitem" className={styles.item} href={it.href} download={it.download} onClick={() => setOpen(false)}>
                <span>{it.label}</span>
                {it.hint && <span className={styles.hint}>{it.hint}</span>}
              </a>
            ) : (
              <button
                key={it.label}
                type="button"
                role="menuitem"
                className={styles.item}
                aria-disabled={it.disabled || undefined}
                onClick={() => {
                  if (it.disabled) return
                  setOpen(false)
                  it.onSelect?.()
                }}
              >
                <span>{it.label}</span>
                {it.hint && <span className={styles.hint}>{it.hint}</span>}
              </button>
            ),
          )}
        </div>
      )}
    </div>
  )
}
