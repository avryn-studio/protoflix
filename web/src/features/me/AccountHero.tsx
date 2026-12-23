import { Check, Pencil } from 'lucide-react'
import { useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Segmented } from '../../design/primitives/Segmented'
import { hues, roleLabel } from '../../lib/household'
import type { Member } from '../../lib/household'
import { LOCALES, localeNames, t } from '../../i18n'
import type { Locale } from '../../i18n'
import { useRadioKeys } from './radioKeys'
import styles from './Account.module.css'

/**
 * Who this account is, in the light of its own colour: the name, changed where it is read,
 * the colour and the language. Choosing a colour relights the room.
 */
export function AccountHero({ me, hue, locale, maxName, onName, onHue, onLocale }: { me: Member; hue: string; locale: Locale; maxName: number; onName: (name: string) => void; onHue: (hue: string) => void; onLocale: (l: Locale) => void }) {
  const tp = t.account.page
  // Typed here, saved when the field is left (one request, not one per key).
  const [name, setName] = useState<string | null>(null)
  const dropped = useRef(false)
  const shown = name ?? me.name
  const { root, onKeyDown, tab } = useRadioKeys(hues, hue, onHue)
  return (
    <header className={styles.hero}>
      <span className={styles.room} aria-hidden="true" />
      <h1 className={styles.srOnly}>{tp.title}</h1>
      <span className={styles.avatar} aria-hidden="true">
        <span className={styles.initial} key={hue + (shown.trim()[0] ?? '')}>{shown.trim()[0] ?? '?'}</span>
      </span>
      <div className={styles.who}>
        <label className={styles.name}>
          <input
            aria-label={tp.displayName}
            value={shown}
            size={Math.max(3, shown.length)}
            maxLength={maxName}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setName(e.target.value)}
            onBlur={() => {
              const next = name?.trim()
              if (!dropped.current && next && next !== me.name) onName(next)
              dropped.current = false
              setName(null)
            }}
            onKeyDown={(e) => {
              if (e.key === 'Escape') dropped.current = true
              if (e.key === 'Enter' || e.key === 'Escape') e.currentTarget.blur()
            }}
          />
          <Pencil size={18} strokeWidth={1.9} aria-hidden="true" />
        </label>
        <p className={styles.role}>
          <span className={styles.roleChip}>{roleLabel[me.role]}</span>
          {me.role === 'admin' ? tp.roleAdmin : me.role === 'child' ? tp.roleChild : tp.roleAdult}
        </p>
      </div>
      <div className={styles.choices}>
        <div className={styles.choice}>
          <span aria-hidden="true">{tp.profileColor}</span>
          <div className={styles.hues} role="radiogroup" aria-label={tp.profileColor} ref={root} onKeyDown={onKeyDown}>
            {hues.map((h, i) => (
              <button key={h} type="button" role="radio" aria-checked={hue === h} aria-label={t.auth.color(h)} tabIndex={tab(i)} className={styles.hue} style={{ '--c': h } as CSSProperties} onClick={() => onHue(h)}>
                <span>
                  <Check size={14} strokeWidth={3} aria-hidden="true" />
                </span>
              </button>
            ))}
          </div>
        </div>
        <div className={styles.choice}>
          <span aria-hidden="true">{tp.language}</span>
          <Segmented label={tp.language} value={locale} onChange={onLocale} options={LOCALES.map((id) => ({ id, label: localeNames[id], lang: id }))} />
        </div>
      </div>
    </header>
  )
}
