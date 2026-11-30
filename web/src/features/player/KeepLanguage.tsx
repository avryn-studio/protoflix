import { Check, Pin } from 'lucide-react'
import { useState } from 'react'
import { languageName, normLanguage, t } from '../../i18n'
import { savePreferences, usePlaybackPreferences } from '../../lib/playbackPrefs'
import { isPreferred, preferLanguage } from '../../lib/preferLanguage'
import { useMe } from '../../lib/serverSession'
import styles from './Player.module.css'

/**
 * « Toujours utiliser cette langue » (frontend.md §3.8): a track chosen by
 * hand counts for this title only, unless the person keeps its language for
 * the next ones. Shown only when it would change something.
 */
export function KeepLanguage({ kind, language }: { kind: 'audio' | 'subtitles'; language?: string | null }) {
  const me = useMe()
  const prefs = usePlaybackPreferences()
  const [kept, setKept] = useState<string | null>(null)
  const lang = normLanguage(language)
  if (!me || !prefs || !lang) return null
  const tk = t.player.keep

  if (isPreferred(prefs, kind, lang)) {
    return kept === lang ? (
      <p className={styles.keepDone} role="status">
        <Check size={14} strokeWidth={2.6} aria-hidden="true" />
        {tk.done}
      </p>
    ) : null
  }
  const name = languageName(lang)
  return (
    <button
      type="button"
      className={styles.keep}
      aria-label={kind === 'audio' ? tk.audioLabel(name) : tk.subtitlesLabel(name)}
      onClick={() => {
        savePreferences(me.id, { ...preferLanguage(prefs, kind, lang), rest: prefs.rest }, prefs.home).then(
          () => setKept(lang),
          () => undefined,
        )
      }}
    >
      <Pin size={14} aria-hidden="true" />
      {tk.action}
    </button>
  )
}
