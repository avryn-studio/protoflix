import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import { useState } from 'react'
import { errorText } from '../../api/errors'
import { Field, Select } from '../../design/primitives/Field'
import { Segmented } from '../../design/primitives/Segmented'
import { Switch } from '../../design/primitives/Switch'
import { commonLanguages, languageName, normLanguage, t } from '../../i18n'
import { MAX_LANGUAGES, savePreferences } from '../../lib/playbackPrefs'
import type { AccountPreferences, SubtitleMode } from '../../lib/playbackPrefs'
import styles from './LanguagePrefs.module.css'

/*
 * The account's playback languages (frontend.md §3.8): audio and subtitles
 * in order of preference, any language, and when subtitles show. The player
 * takes the first one present in each file.
 */

const MODES: SubtitleMode[] = ['off', 'forced_only', 'always', 'hearing_impaired']

export function LanguagePrefs({ accountId, prefs }: { accountId: string; prefs: AccountPreferences }) {
  const [error, setError] = useState('')
  const save = (patch: Partial<AccountPreferences>) => {
    setError('')
    savePreferences(accountId, { ...prefs, ...patch }, prefs.home).catch((e) => setError(errorText(e, 'general')))
  }
  const tl = t.account.languages
  const mode = tl.modes[prefs.subtitle_mode] ?? tl.modes.always

  // Each block is a row of the account page: its rule above, its room, its title's size.
  return (
    <>
      <div className={styles.row}>
        <LanguageList
          label={tl.audio}
          empty={tl.audioEmpty}
          hint={tl.audioHint}
          value={prefs.audio_languages}
          onChange={(l) => save({ audio_languages: l })}
        />
      </div>
      <div className={styles.row}>
        <Field label={tl.subtitles} hint={mode.hint}>
          <Segmented label={tl.subtitles} value={prefs.subtitle_mode} onChange={(v) => save({ subtitle_mode: v })} options={MODES.map((id) => ({ id, label: tl.modes[id].label }))} />
        </Field>
        {/* The languages belong to the subtitles shown: under them, in the same row. */}
        {prefs.subtitle_mode !== 'off' && prefs.subtitle_mode !== 'forced_only' && (
          <LanguageList
            label={tl.subtitleLanguages}
            empty={tl.subtitleEmpty}
            hint={tl.subtitleHint}
            value={prefs.subtitle_languages}
            onChange={(l) => save({ subtitle_languages: l })}
          />
        )}
      </div>
      {prefs.home === 'server' && (
        // Applied by the server when it converts the sound: kept with the account only.
        // A switch beside its words, in the account colour, like the other switches of the page.
        <div className={styles.row}>
          <Field inline label={tl.voice} hint={tl.voiceHint}>
            <Switch hue="var(--hue)" label={tl.voice} checked={prefs.rest?.voice_boost === true} onChange={(on) => save({ rest: { ...prefs.rest, voice_boost: on } })} />
          </Field>
          {/* Drawn by the server too: on unless the account turned it off. */}
          <Field inline label={tl.styled} hint={tl.styledHint}>
            <Switch hue="var(--hue)" label={tl.styled} checked={prefs.rest?.burn_styled_subtitles !== false} onChange={(on) => save({ rest: { ...prefs.rest, burn_styled_subtitles: on } })} />
          </Field>
        </div>
      )}
      {prefs.home === 'browser' && (
        <p className={styles.note}>{tl.inBrowser}</p>
      )}
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
    </>
  )
}

/** An ordered list of languages: add any, remove, move up or down. */
function LanguageList({ label, hint, empty, value, onChange }: { label: string; hint: string; empty: string; value: string[]; onChange: (l: string[]) => void }) {
  const [adding, setAdding] = useState('')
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
        <ol className={styles.items}>
          {value.map((l, i) => (
            <li key={l} className={styles.item}>
              <span className={styles.rank} aria-hidden="true">
                {i + 1}
              </span>
              <span className={styles.name}>{languageName(l)}</span>
              <button type="button" className={styles.icon} disabled={i === 0} onClick={() => move(i, -1)} aria-label={tl.moveUp(languageName(l))}>
                <ArrowUp size={14} aria-hidden="true" />
              </button>
              <button type="button" className={styles.icon} disabled={i === value.length - 1} onClick={() => move(i, 1)} aria-label={tl.moveDown(languageName(l))}>
                <ArrowDown size={14} aria-hidden="true" />
              </button>
              <button type="button" className={styles.icon} onClick={() => onChange(value.filter((x) => x !== l))} aria-label={tl.remove(languageName(l))}>
                <X size={14} aria-hidden="true" />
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
        <button
          type="button"
          className={styles.addBtn}
          disabled={!adding || full}
          onClick={() => {
            onChange([...value, adding])
            setAdding('')
          }}
        >
          <Plus size={14} aria-hidden="true" /> {t.common.add}
        </button>
      </div>
    </div>
  )
}
