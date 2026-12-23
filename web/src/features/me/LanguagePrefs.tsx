import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import { useId, useState } from 'react'
import { Button } from '../../design/primitives/Button'
import { Select } from '../../design/primitives/Field'
import { Switch } from '../../design/primitives/Switch'
import { commonLanguages, languageName, normLanguage, t } from '../../i18n'
import { MAX_LANGUAGES, savePreferences } from '../../lib/playbackPrefs'
import type { AccountPreferences, SubtitleMode } from '../../lib/playbackPrefs'
import { useSlidingRows } from './accountMotion'
import { Follow, Setting } from './accountParts'
import { useRadioKeys } from './radioKeys'
import styles from './LanguagePrefs.module.css'

/*
 * The account's playback languages (frontend.md §3.8): audio and subtitles
 * in order of preference, any language, and when subtitles show. The player
 * takes the first one present in each file.
 */

const MODES: SubtitleMode[] = ['off', 'forced_only', 'always', 'hearing_impaired']

/** `done` follows a save: it says « saved », or what went wrong. */
export type LanguagesProps = { accountId: string; prefs: AccountPreferences; done: (p: Promise<unknown>) => void }

const saver =
  ({ accountId, prefs, done }: LanguagesProps) =>
  (patch: Partial<AccountPreferences>) =>
    done(savePreferences(accountId, { ...prefs, ...patch }, prefs.home))

/** Said where the languages are, while an older server cannot keep them. */
const InBrowser = ({ prefs }: LanguagesProps) => (prefs.home === 'browser' ? <p className={styles.note}>{t.account.languages.inBrowser}</p> : null)

export function SoundLanguages(p: LanguagesProps) {
  const tl = t.account.languages
  return (
    <Follow>
      <LanguageList label={tl.audio} empty={tl.audioEmpty} hint={tl.audioHint} value={p.prefs.audio_languages} onChange={(l) => saver(p)({ audio_languages: l })} />
      <InBrowser {...p} />
    </Follow>
  )
}

export function SubtitleLanguages(p: LanguagesProps) {
  const tl = t.account.languages
  const save = saver(p)
  const mode = p.prefs.subtitle_mode
  return (
    <Follow>
      <Modes value={mode} onChange={(m) => save({ subtitle_mode: m })} />
      {/* The languages belong to the subtitles shown: under them, only when there are some. */}
      {mode !== 'off' && mode !== 'forced_only' && (
        <LanguageList label={tl.subtitleLanguages} empty={tl.subtitleEmpty} hint={tl.subtitleHint} value={p.prefs.subtitle_languages} onChange={(l) => save({ subtitle_languages: l })} />
      )}
      <InBrowser {...p} />
    </Follow>
  )
}

/** Applied by the server when it converts the sound: kept with the account only. */
export function VoiceBoost(p: LanguagesProps) {
  const tl = t.account.languages
  if (p.prefs.home !== 'server') return null
  return (
    <Setting toggle label={tl.voice} hint={tl.voiceHint}>
      <Switch hue="var(--hue)" label={tl.voice} checked={p.prefs.rest?.voice_boost === true} onChange={(on) => saver(p)({ rest: { ...p.prefs.rest, voice_boost: on } })} />
    </Setting>
  )
}

/** Drawn by the server too: on unless the account turned it off. */
export function StyledSubtitles(p: LanguagesProps) {
  const tl = t.account.languages
  if (p.prefs.home !== 'server') return null
  return (
    <Setting toggle label={tl.styled} hint={tl.styledHint}>
      <Switch hue="var(--hue)" label={tl.styled} checked={p.prefs.rest?.burn_styled_subtitles !== false} onChange={(on) => saver(p)({ rest: { ...p.prefs.rest, burn_styled_subtitles: on } })} />
    </Setting>
  )
}

/** When subtitles show: each choice says what it does, before it is chosen. */
function Modes({ value, onChange }: { value: SubtitleMode; onChange: (m: SubtitleMode) => void }) {
  const tl = t.account.languages
  const id = useId()
  const { root, onKeyDown, tab } = useRadioKeys(MODES, value, onChange)
  return (
    <div className={styles.modes} role="radiogroup" aria-label={tl.subtitles} ref={root} onKeyDown={onKeyDown}>
      {MODES.map((m, i) => (
        <button key={m} type="button" role="radio" aria-checked={m === value} aria-labelledby={`${id}-${m}`} aria-describedby={`${id}-${m}-hint`} tabIndex={tab(i)} className={styles.mode} onClick={() => onChange(m)}>
          <span className={styles.mark} aria-hidden="true" />
          <span id={`${id}-${m}`} className={styles.modeName}>
            {tl.modes[m].label}
          </span>
          <span id={`${id}-${m}-hint`} className={styles.modeHint}>
            {tl.modes[m].hint}
          </span>
        </button>
      ))}
    </div>
  )
}

/** An ordered list of languages: add any, remove, move up or down. */
function LanguageList({ label, hint, empty, value, onChange }: { label: string; hint: string; empty: string; value: string[]; onChange: (l: string[]) => void }) {
  const [adding, setAdding] = useState('')
  const rows = useSlidingRows<HTMLOListElement>()
  const tl = t.account.languages
  const known = new Set(value.map(normLanguage))
  const full = value.length >= MAX_LANGUAGES
  // Every language Intl can name, the common ones first.
  const offers = commonLanguages.filter((l) => !known.has(l))
  const move = (i: number, by: -1 | 1) => {
    const next = [...value]
    const [x] = next.splice(i, 1)
    next.splice(i + by, 0, x)
    onChange(next)
  }
  return (
    <div className={styles.list}>
      <div className={styles.listHead}>
        <span className={styles.listLabel}>{label}</span>
        <span className={styles.listHint}>{hint}</span>
      </div>
      {value.length === 0 ? (
        <p className={styles.empty}>{empty}</p>
      ) : (
        <ol className={styles.items} ref={rows}>
          {value.map((l, i) => (
            <li key={l} data-row={l} className={styles.item}>
              <span className={styles.rank} aria-hidden="true">
                {i + 1}
              </span>
              <span className={styles.name}>{languageName(l)}</span>
              <button type="button" className={styles.icon} disabled={i === 0} onClick={() => move(i, -1)} aria-label={tl.moveUp(languageName(l))}>
                <ArrowUp size={16} aria-hidden="true" />
              </button>
              <button type="button" className={styles.icon} disabled={i === value.length - 1} onClick={() => move(i, 1)} aria-label={tl.moveDown(languageName(l))}>
                <ArrowDown size={16} aria-hidden="true" />
              </button>
              <button type="button" className={styles.icon} onClick={() => onChange(value.filter((x) => x !== l))} aria-label={tl.remove(languageName(l))}>
                <X size={16} aria-hidden="true" />
              </button>
            </li>
          ))}
        </ol>
      )}
      <div className={styles.add}>
        <Select value={adding} onChange={(e) => setAdding(e.target.value)} disabled={full} aria-label={tl.addTo(label)}>
          <option value="">{full ? tl.full(MAX_LANGUAGES) : tl.pick}</option>
          {offers.map((l) => (
            <option key={l} value={l}>
              {languageName(l)}
            </option>
          ))}
        </Select>
        <Button
          type="button"
          variant="secondary"
          icon={<Plus size={16} aria-hidden="true" />}
          disabled={!adding || full}
          onClick={() => {
            onChange([...value, adding])
            setAdding('')
          }}
        >
          {t.common.add}
        </Button>
      </div>
    </div>
  )
}
