import { useEffect, useMemo, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { Search } from 'lucide-react'
import { t } from '../../../i18n'
import { CardSheet } from './CardSheet'
import { FAMILIES, familyIcon, familyOf, hueOf } from './families'
import type { CardDoc } from './families'
import { Floating } from './Floating'
import { label } from './model'
import type { Card } from './model'
import { takes, typeLabel } from './pins'
import type { From } from './pins'
import styles from './QuickAdd.module.css'

/*
 * « What do you want to do? »: the cards, searched by their name and by what
 * they do, at the place of the right-click. When a wire is dropped in the void,
 * only the cards that can take it are offered, and the new card comes linked.
 * The card under the cursor shows its whole sheet beside the list.
 */

type Props = {
  at: { x: number; y: number }
  cards: Card[]
  locale: string
  inFunction: boolean
  from?: From | null
  docs: Record<string, CardDoc> | null
  onPick: (card: Card) => void
  onClose: () => void
}

const norm = (s: string) =>
  s
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()

export function QuickAdd({ at, cards, locale, inFunction, from, docs, onPick, onClose }: Props) {
  const ts = t.server.studio
  const tq = ts.workbench.quick
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)

  const found = useMemo(() => {
    const usable = cards.filter((c) => (!c.only || (c.only === 'function') === inFunction) && (!from || takes(c, from)))
    const q = norm(query.trim())
    if (!q) return FAMILIES.flatMap((f) => usable.filter((c) => c.family === f))
    const score = (c: Card) => {
      const name = norm(label(c.label, locale))
      if (name.startsWith(q)) return 0
      if (name.split(/\s+/).some((w) => w.startsWith(q))) return 1
      if (name.includes(q)) return 2
      const d = docs?.[c.kind]
      if (d && norm(`${d.what} ${d.when}`).includes(q)) return 3
      if (norm(`${c.kind} ${label(c.help, locale)}`).includes(q)) return 4
      return 9
    }
    return usable
      .map((c) => ({ c, s: score(c) }))
      .filter((x) => x.s < 9)
      .sort((a, b) => a.s - b.s)
      .map((x) => x.c)
  }, [cards, query, inFunction, from, locale, docs])

  useEffect(() => input.current?.focus({ preventScroll: true }), [])
  useEffect(() => {
    list.current?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.scrollIntoView?.({ block: 'nearest' })
  }, [active])

  // A press outside closes it.
  useEffect(() => {
    const down = (e: PointerEvent) => {
      if (!(e.target as Element).closest?.('[data-quick-add]')) onClose()
    }
    document.addEventListener('pointerdown', down, true)
    return () => document.removeEventListener('pointerdown', down, true)
  }, [onClose])

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((i) => (found.length ? (i + (e.key === 'ArrowDown' ? 1 : found.length - 1)) % found.length : 0))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      if (found[active]) onPick(found[active])
    } else if (e.key === 'Escape') {
      e.preventDefault()
      onClose()
    }
  }

  const current = found[Math.min(active, found.length - 1)]
  // Without a search, each family opens with its name.
  const heads = found.map((c, i) => !query.trim() && (i === 0 || familyOf(found[i - 1]) !== familyOf(c)))
  return (
    <Floating anchor={at} side="right" gap={4} kind="menu" interactive className={styles.shell}>
      <div className={styles.box} data-quick-add role="dialog" aria-label={tq.title} onKeyDown={onKey}>
        <div className={styles.left}>
          <label className={styles.search}>
            <Search size={16} aria-hidden="true" />
            <input
              ref={input}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
                setActive(0)
              }}
              placeholder={tq.search}
              aria-label={tq.search}
              role="combobox"
              aria-expanded="true"
              aria-controls="quick-add-list"
              aria-activedescendant={current ? `quick-${current.kind}` : undefined}
              spellCheck={false}
            />
          </label>
          {from && <p className={styles.filter}>{tq.linked(from.exec ? ts.typeNames.exec : typeLabel(from.type))}</p>}
          <div ref={list} className={styles.list} id="quick-add-list" role="listbox" aria-label={tq.title}>
            {found.map((c, i) => {
              const family = familyOf(c)
              const Icon = familyIcon[family]
              const head = heads[i]
              return (
                <div key={c.kind} role="presentation">
                  {head && <div className={styles.group}>{ts.families[family as keyof typeof ts.families] ?? family}</div>}
                  <div
                    id={`quick-${c.kind}`}
                    role="option"
                    aria-selected={i === active}
                    data-index={i}
                    className={styles.option}
                    /* i18n-ignore: CSS values */
                    style={{ ['--hue' as string]: hueOf(family) }}
                    onPointerMove={() => setActive(i)}
                    onClick={() => onPick(c)}
                  >
                    <span className={styles.icon} aria-hidden="true">
                      <Icon size={14} />
                    </span>
                    <span className={styles.texts}>
                      <span className={styles.name}>{label(c.label, locale)}</span>
                      {docs?.[c.kind]?.what && <span className={styles.what}>{docs[c.kind].what}</span>}
                    </span>
                  </div>
                </div>
              )
            })}
            {!found.length && <p className={styles.none}>{tq.none}</p>}
          </div>
          <p className={styles.hint}>{tq.hint}</p>
        </div>
        <div className={styles.right} aria-live="polite">
          {current && <CardSheet key={current.kind} card={current} doc={docs?.[current.kind]} locale={locale} />}
        </div>
      </div>
    </Floating>
  )
}
