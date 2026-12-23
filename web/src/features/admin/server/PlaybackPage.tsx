import { t } from '../../../i18n'
import { DeviceRefusals } from '../DeviceRefusals'
import { KeepUpSetting } from '../KeepUpSetting'
import { PlaybackFirstSetting } from '../PlaybackFirstSetting'
import { PageHeader } from '../ui'
import styles from './parts.module.css'

/** Gestion › Serveur › Lecture: what comes first, and what the devices taught the server. */
export function PlaybackPage() {
  const ts = t.server.area.sections.playback
  return (
    <>
      <PageHeader title={ts.title} description={ts.lead} />
      <div className={styles.section}>
        <div className={styles.rows}>
          <PlaybackFirstSetting />
          <KeepUpSetting />
        </div>
      </div>
      <DeviceRefusals />
    </>
  )
}
