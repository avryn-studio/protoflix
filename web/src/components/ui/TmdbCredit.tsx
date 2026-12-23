import logo from '../../assets/tmdb.svg?no-inline'
import { t } from '../../i18n'
import styles from './TmdbCredit.module.css'

/**
 * Where the posters and overviews come from. TMDB asks for its logo, unchanged and less prominent than ours, and for its
 * notice word for word, in English whatever the language of the interface.
 */
export function TmdbCredit() {
  return (
    <aside className={styles.credit} aria-label={t.ui.tmdb.label}>
      <a href="https://www.themoviedb.org" target="_blank" rel="noreferrer noopener">
        <img src={logo} width="92" height="12" alt={name} loading="lazy" />
      </a>
      <div>
        <p>{t.ui.tmdb.lead}</p>
        <p lang="en">{notice}</p>
      </div>
    </aside>
  )
}

// i18n-ignore: TMDB's own words, required as they are
const name = 'TMDB' // i18n-ignore: a name
const notice = 'This product uses TMDB and the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB.'
