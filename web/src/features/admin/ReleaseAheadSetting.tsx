import { useState } from 'react'
import { errorText } from '../../api/errors'
import { transcodeApi, transcodeSettingsResource } from '../../api/resources/admin'
import { at, mutate, useResource } from '../../api/store'
import { Segmented } from '../../design/primitives/Segmented'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import styles from './LiveServerPage.module.css'
import { refreshTranscoding } from './transcodeRefresh'

const choices = [5, 10, 15, 20] as const
type Choice = `${(typeof choices)[number]}`

/**
 * How far ahead of its player a conversion all on the card works before it
 * stops and gives its place back (server: transcoding release.go). Shown only
 * where a card converts.
 */
export function ReleaseAheadSetting() {
  const set = useResource(transcodeSettingsResource)
  const [error, setError] = useState('')
  const tk = t.server.releaseAhead
  if (!set.data?.hybrid_available) return null
  const minutes = set.data.release_ahead_minutes || 10
  // A value set through the API outside the choices shows as the nearest one.
  const value = String(choices.reduce((a, b) => (Math.abs(b - minutes) < Math.abs(a - minutes) ? b : a))) as Choice

  const choose = (v: Choice) => {
    setError('')
    const n = Number(v)
    mutate(() => transcodeApi.setReleaseAhead(n), {
      optimistic: [{ target: at(transcodeSettingsResource), update: (c) => ({ ...(c as object), release_ahead_minutes: n }) }],
    })
      .then(() => {
        refreshTranscoding()
        toast(tk.saved)
      })
      .catch((e) => setError(errorText(e, 'general')))
  }

  return (
    <section className={styles.section} aria-labelledby="release-ahead">
      <header className={styles.sectionHead}>
        <h2 id="release-ahead">{tk.title}</h2>
        <p>{tk.hint}</p>
      </header>
      <Segmented<Choice>
        label={tk.label}
        value={value}
        onChange={choose}
        options={choices.map((n) => ({ id: String(n) as Choice, label: tk.minutes(n) }))}
      />
      <p className={styles.wait}>{tk.text(minutes)}</p>
      {error && (
        <p className={styles.wait} role="alert">
          {error}
        </p>
      )}
    </section>
  )
}
