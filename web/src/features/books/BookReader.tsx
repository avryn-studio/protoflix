import { Languages } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { useResource, useResourceIf } from '../../api/store'
import { normLanguage, t } from '../../i18n'
import { bookResource, readable } from './data'
import { ReaderPage } from './ReaderPage'
import { asRead, isTranslation, madeName, translated, translationsResource } from './translated'
import styles from './Translations.module.css'

/** The reader, and what goes from the original of a book to its translations and back (ADR 0076). */
export function BookReader() {
  const { id = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const book = useResource(bookResource, id).data
  const names = useResourceIf(!!book && translated(book), translationsResource, id).data?.items
  const [to, setTo] = useState('')

  // Closing a text writes its place, a moment later: the other opens about as far.
  useEffect(() => {
    if (!to) return
    const timer = setTimeout(() => {
      setParams({ fichier: to }, { replace: true })
      setTo('')
    }, 450)
    return () => clearTimeout(timer)
  }, [to, setParams])

  const files = book ? readable(book) : []
  const open = files.find((f) => f.id === params.get('fichier')) ?? files.find((f) => f.id === book?.progress?.file_id) ?? files[0]
  const originals = files.filter((f) => !isTranslation(f))
  // A translation is read aloud in its own language.
  const made = names?.find((x) => x.id === open?.id)?.language
  return (
    <>
      {!to && <ReaderPage language={(made !== asRead && normLanguage(made)) || undefined} />}
      {names && open && files.length > originals.length && (
        <label className={styles.swap}>
          <Languages size={16} aria-hidden="true" />
          <span className="visually-hidden">{t.books.translation.text}</span>
          <select value={to || open.id} disabled={!!to} onChange={(e) => setTo(e.target.value)}>
            {originals.map((f) => (
              <option key={f.id} value={f.id}>
                {originals.length > 1 ? `${t.books.translation.original} (${f.format.toUpperCase()})` : t.books.translation.original}
              </option>
            ))}
            {files.filter(isTranslation).map((f) => (
              <option key={f.id} value={f.id}>
                {madeName(names.find((x) => x.id === f.id)?.language)}
              </option>
            ))}
          </select>
        </label>
      )}
    </>
  )
}
