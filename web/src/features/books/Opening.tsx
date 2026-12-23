import { useState } from 'react'
import { t } from '../../i18n'
import { coverOf } from './data'
import styles from './Reader.module.css'

/** The cover, for the moment the book takes to open. */
export function Opening({ id }: { id: string }) {
  const [bare, setBare] = useState(false)
  return (
    <div className={styles.waiting} role="status">
      {!bare && <img className={styles.cover} src={coverOf(id)} alt="" onError={() => setBare(true)} />}
      <p>{t.books.reader.opening}</p>
    </div>
  )
}
