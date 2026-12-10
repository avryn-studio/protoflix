import { useState } from 'react'
import { errorText } from '../../api/errors'
import { serverInfoResource } from '../../api/resources/admin'
import { at, mutate, useResource } from '../../api/store'
import { Segmented } from '../../design/primitives/Segmented'
import { LOCALES, localeNames, supported, t, type Locale } from '../../i18n'
import { saveServerLocale } from '../../lib/languageSettings'
import styles from './LiveServerPage.module.css'

/**
 * The server's default language (frontend.md §3.8): the login screen's and
 * new accounts'. Changing it leaves every existing account's language alone.
 */
export function ServerLanguage() {
  const info = useResource(serverInfoResource)
  const [error, setError] = useState('')
  const tl = t.server.language
  if (!info.data) return null
  const value = supported(info.data.default_locale) ?? 'fr'

  const choose = (v: Locale) => {
    setError('')
    mutate(() => saveServerLocale(v), {
      optimistic: [{ target: at(serverInfoResource), update: (c) => ({ ...(c as object), default_locale: v }) }],
    }).catch((e) => setError(errorText(e, 'general')))
  }

  return (
    <section className={styles.section} aria-labelledby="server-language">
      <header className={styles.sectionHead}>
        <h2 id="server-language">{tl.title}</h2>
        <p>{tl.hint}</p>
      </header>
      <Segmented label={tl.label} value={value} onChange={choose} options={LOCALES.map((id) => ({ id, label: localeNames[id], lang: id }))} />
      {error && (
        <p className={styles.wait} role="alert">
          {error}
        </p>
      )}
    </section>
  )
}
