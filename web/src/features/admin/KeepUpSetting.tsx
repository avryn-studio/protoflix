import { useState } from 'react'
import { errorText } from '../../api/errors'
import { transcodeApi, transcodeSettingsResource, type WhenTooSlow } from '../../api/resources/admin'
import { at, mutate, useResource } from '../../api/store'
import { Segmented } from '../../design/primitives/Segmented'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { Row } from './server/parts'
import styles from './server/parts.module.css'

/**
 * What a conversion that cannot keep up does (« Jamais de pause »): the planned
 * resolution, the default, or a lower one for the rest of the playback. No
 * quality is given up unless an administrator chooses so here.
 */
export function KeepUpSetting() {
  const set = useResource(transcodeSettingsResource)
  const [error, setError] = useState('')
  const tk = t.server.keepUp
  if (!set.data) return null
  const value = set.data.when_too_slow === 'never_pause' ? 'never_pause' : 'best_quality'

  const choose = (v: WhenTooSlow) => {
    setError('')
    mutate(() => transcodeApi.setWhenTooSlow(v), {
      optimistic: [{ target: at(transcodeSettingsResource), update: (c) => ({ ...(c as object), when_too_slow: v }) }],
    })
      .then(() => toast(tk.saved))
      .catch((e) => setError(errorText(e, 'general')))
  }

  return (
    <Row
      title={tk.title}
      hint={tk.hint}
      error={error}
      below={
        <p className={styles.effect} aria-live="polite">
          <span key={value} className={styles.effectText}>{value === 'never_pause' ? tk.neverPauseText : tk.bestText}</span>
        </p>
      }
    >
      <Segmented<WhenTooSlow>
        label={tk.label}
        value={value}
        onChange={choose}
        options={[
          { id: 'best_quality', label: tk.best },
          { id: 'never_pause', label: tk.neverPause },
        ]}
      />
    </Row>
  )
}
