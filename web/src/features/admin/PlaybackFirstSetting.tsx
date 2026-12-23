import { useState } from 'react'
import { errorText } from '../../api/errors'
import { transcodeApi, transcodeSettingsResource } from '../../api/resources/admin'
import { at, mutate, useResource } from '../../api/store'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { Row } from './server/parts'

/**
 * « Priorité à la lecture » (ADR 0068): downloads and heavy tasks give way to
 * what is watched. On unless an administrator turns it off.
 */
export function PlaybackFirstSetting() {
  const set = useResource(transcodeSettingsResource)
  const [error, setError] = useState('')
  const tk = t.server.playbackFirst
  if (!set.data) return null

  const change = (on: boolean) => {
    setError('')
    mutate(() => transcodeApi.setPlaybackFirst(on), {
      optimistic: [{ target: at(transcodeSettingsResource), update: (c) => ({ ...(c as object), playback_first: on }) }],
    })
      .then(() => toast(tk.saved(on)))
      .catch((e) => setError(errorText(e, 'general')))
  }

  return (
    <Row title={tk.title} hint={tk.text} error={error} asLabel>
      <Switch checked={set.data.playback_first} onChange={change} />
    </Row>
  )
}
