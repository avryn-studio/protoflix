import { t } from '../../../i18n'
import { ServerLanguage } from '../ServerLanguage'
import { ServerName } from '../ServerName'
import { PageHeader } from '../ui'
import styles from './parts.module.css'

/** Gestion › Serveur › Nom et langue. */
export function GeneralPage() {
  const ts = t.server.area.sections.general
  return (
    <>
      <PageHeader title={ts.title} description={ts.lead} />
      <div className={styles.section}>
        <div className={styles.rows}>
          <ServerName />
          <ServerLanguage />
        </div>
      </div>
    </>
  )
}
