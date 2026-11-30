import { Link } from 'react-router-dom'
import { t } from '../../i18n'
import styles from './TvSources.module.css'

/** A source switched off in the catalogue: say so, and where to switch it on. */
export function ModuleOffNote({ id, text }: { id: string; text: string }) {
  return (
    <p className={styles.hint}>
      {text} <Link to={`/admin/modules?module=${encodeURIComponent(id)}`}>{t.manage.tv.openCatalogue}</Link>
    </p>
  )
}
