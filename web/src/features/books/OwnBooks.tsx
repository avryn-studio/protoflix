import type { ApiBook } from './data'
import { BookCard } from './parts'
import styles from './Books.module.css'

/** The books of a private space, in « Ma bibliothèque ». */
export function OwnBooks({ books }: { books: ApiBook[] }) {
  return (
    <ul className={styles.grid}>
      {books.map((b) => (
        <li key={b.id} className={styles.cell}>
          <BookCard book={b} />
        </li>
      ))}
    </ul>
  )
}
