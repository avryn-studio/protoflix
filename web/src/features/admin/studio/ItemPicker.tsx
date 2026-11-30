import { useEffect, useId, useState } from 'react'
import { Film, X } from 'lucide-react'
import { t } from '../../../i18n'
import { api } from '../../../lib/api'
import type { ApiItem } from '../../../lib/library'
import styles from './ItemPicker.module.css'

/*
 * A work of the library, found by its title: what a trial passes to a screen of
 * a work's page or of the player, instead of an id typed from memory.
 */

type Chosen = { id: string; title: string }

export function ItemPicker({ value, onChange, label }: { value: Chosen | null; onChange: (v: Chosen | null) => void; label: string }) {
  const ti = t.server.studio.itemPicker
  const kinds = t.catalog.kinds as Record<string, string>
  const [q, setQ] = useState('')
  const [found, setFound] = useState<{ q: string; items: ApiItem[] }>({ q: '', items: [] })
  const [open, setOpen] = useState(false)
  const [at, setAt] = useState(0)
  const list = useId()
  const query = q.trim()
  // The library's own search, a moment after typing stops.
  useEffect(() => {
    if (!query) return
    const run = { live: true }
    const timer = window.setTimeout(() => {
      // i18n-ignore: API path
      api<{ items: ApiItem[] }>(`/api/v1/search?q=${encodeURIComponent(query)}&limit=6`)
        .then((page) => run.live && setFound({ q: query, items: page.items }))
        .catch(() => run.live && setFound({ q: query, items: [] }))
    }, 180)
    return () => {
      run.live = false
      window.clearTimeout(timer)
    }
  }, [query])
  const items = found.q === query && query ? found.items : []
  const choose = (it: ApiItem) => {
    onChange({ id: it.id, title: it.year ? `${it.title} (${it.year})` : it.title })
    setQ('')
    setOpen(false)
  }

  if (value) {
    return (
      <span className={styles.chosen}>
        <Film size={13} aria-hidden="true" />
        <span className={styles.title}>{value.title}</span>
        <button type="button" onClick={() => onChange(null)} aria-label={ti.clear(value.title)} title={ti.clear(value.title)}>
          <X size={13} aria-hidden="true" />
        </button>
      </span>
    )
  }
  return (
    <div className={styles.picker}>
      <input
        value={q}
        onChange={(e) => {
          setQ(e.target.value)
          setOpen(true)
          setAt(0)
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => window.setTimeout(() => setOpen(false), 150)}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
            e.preventDefault()
            setAt((i) => (items.length ? (i + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length : 0))
          } else if (e.key === 'Enter' && items[at]) {
            e.preventDefault()
            choose(items[at])
          } else if (e.key === 'Escape') setOpen(false)
        }}
        placeholder={ti.placeholder}
        aria-label={label}
        role="combobox"
        aria-expanded={open && items.length > 0}
        aria-controls={list}
        aria-autocomplete="list"
      />
      {open && query && (
        <ul className={styles.list} id={list} role="listbox" aria-label={label}>
          {items.length ? (
            items.map((it, i) => (
              <li key={it.id} role="option" aria-selected={i === at} onPointerDown={(e) => e.preventDefault()} onClick={() => choose(it)}>
                <span className={styles.title}>{it.title}</span>
                <span className={styles.meta}>{[kinds[it.kind] ?? it.kind, it.year].filter(Boolean).join(' · ')}</span>
              </li>
            ))
          ) : (
            <li className={styles.none} aria-disabled="true">
              {found.q === query ? ti.none : ti.searching}
            </li>
          )}
        </ul>
      )}
    </div>
  )
}
