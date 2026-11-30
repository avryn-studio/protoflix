import { Search, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import type { Channel, ChannelCategory, Program } from '../../data/tv'
import styles from './ChannelDrawer.module.css'
import { t as dict } from '../../i18n'

const themes: (ChannelCategory | 'all')[] = ['all', 'tnt', 'general', 'news', 'sport', 'docs', 'kids', 'music', 'regional', 'international', 'iptv']

const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()

type Props = {
  channels: Channel[]
  current: string
  onAir: (channelId: string) => Program
  clock: number
  onPick: (channel: Channel) => void
  onClose: () => void
}

/** Every channel, from inside the player: what is on, one click away. */
export function ChannelDrawer({ channels, current, onAir, clock, onPick, onClose }: Props) {
  const here = channels.find((c) => c.id === current)
  const [theme, setTheme] = useState<ChannelCategory | 'all'>(here?.category ?? 'all')
  const [query, setQuery] = useState('')
  const currentRow = useRef<HTMLButtonElement>(null)
  const q = fold(query.trim())
  const tt = dict.tv

  const present = useMemo(() => new Set(channels.map((c) => c.category)), [channels])
  const list = channels.filter((c) => (q ? fold(c.name).includes(q) || String(c.number) === q : theme === 'all' || c.category === theme))

  // Opens on the channel being watched.
  useEffect(() => {
    currentRow.current?.scrollIntoView({ block: 'center' })
  }, [])

  return (
    <aside className={styles.drawer} aria-label={tt.channels} onClick={(e) => e.stopPropagation()}>
      <header className={styles.head}>
        <h2 className={styles.title}>{tt.channels}</h2>
        <button className={styles.close} onClick={onClose} aria-label={tt.drawer.close}>
          <X size={18} />
        </button>
      </header>

      <label className={styles.find}>
        <Search size={15} aria-hidden="true" />
        <input type="search" placeholder={tt.searchPlaceholder} value={query} onChange={(e) => setQuery(e.target.value)} aria-label={tt.searchLabel} />
      </label>

      <div className={styles.themes} role="group" aria-label={tt.themes}>
        {themes
          .filter((id) => id === 'all' || present.has(id))
          .map((id) => (
            <button
              key={id}
              className={styles.theme}
              aria-pressed={!q && theme === id}
              onClick={() => {
                setTheme(id)
                setQuery('')
              }}
            >
              {tt.categories[id]}
            </button>
          ))}
      </div>

      <ol className={styles.list} key={`${theme}-${q}`}>
        {list.length === 0 && <li className={styles.empty}>{tt.noMatch}</li>}
        {list.map((c, i) => {
          const p = onAir(c.id)
          const on = c.id === current
          const progress = Math.min(1, Math.max(0, (clock - p.start) / Math.max(1, p.end - p.start)))
          return (
            <li key={c.id} style={{ '--i': Math.min(i, 12), '--ch': c.color } as CSSProperties}>
              <button className={styles.row} ref={on ? currentRow : undefined} data-current={on || undefined} onClick={() => (on ? onClose() : onPick(c))}>
                <span className={`${styles.number} tabular`}>{c.number}</span>
                <span className={styles.mark} aria-hidden="true">
                  {c.logo ? <img src={c.logo} alt="" loading="lazy" decoding="async" /> : c.short}
                </span>
                <span className={styles.text}>
                  <span className={styles.name}>
                    {c.name}
                    {on && <b className={styles.onNow}>{tt.drawer.current}</b>}
                  </span>
                  <span className={styles.programme}>{p.title === c.name ? tt.noProgramme : p.title}</span>
                  {p.title !== c.name && (
                    <span className={styles.bar} aria-hidden="true">
                      <span style={{ transform: `scaleX(${progress})` }} />
                    </span>
                  )}
                </span>
              </button>
            </li>
          )
        })}
      </ol>
    </aside>
  )
}
