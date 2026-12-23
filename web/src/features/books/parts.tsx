import { Check, Lock } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { cardFrame, onCardKeys } from '../../lib/cardKeys'
import { bookPath, readerPath } from '../../lib/books'
import { t } from '../../i18n'
import { clothOf } from './tone'
import { coverOf, names, percentText } from './data'
import type { ApiBook, BookGroup } from './data'
import styles from './Books.module.css'

type Shown = { id: string; title: string; authors: { name: string }[]; cover_url: string | null }

/** The cover, whole and in its own proportions; without one, a bound volume with its title on it. */
export function Cover({ book, className, eager }: { book: Shown; className?: string; eager?: boolean }) {
  const [failed, setFailed] = useState<string | null>(null)
  if (!book.cover_url || failed === book.cover_url) {
    return (
      <span className={`${styles.cloth} ${className ?? ''}`} style={{ '--cloth': clothOf(book.id) } as CSSProperties} aria-hidden="true">
        <span className={styles.clothTitle}>{book.title || t.books.untitled}</span>
        {book.authors.length > 0 && <span className={styles.clothAuthor}>{names(book.authors)}</span>}
      </span>
    )
  }
  return <img className={`${styles.cover} ${className ?? ''}`} src={book.cover_url} alt="" loading={eager ? 'eager' : 'lazy'} decoding="async" draggable={false} onError={() => setFailed(book.cover_url)} />
}

const seriesLine = (b: ApiBook) => (b.series ? [b.series.name, b.series.index != null ? t.books.volume(String(b.series.index)) : ''].filter(Boolean).join(', ') : '')

/** A book on the shelf: its cover, standing on the row's line, then its title and its author. */
export function BookCard({ book, series }: { book: ApiBook; series?: boolean }) {
  const p = book.progress
  const locked = book.formats.length === 0
  const said = [book.title, t.books.by(names(book.authors)), seriesLine(book), p?.finished ? t.books.finished : p ? t.books.percent(percentText(p.percent)) : ''].filter(Boolean).join(', ')
  return (
    <Link to={bookPath(book.id)} viewTransition className={styles.card} aria-label={said} {...cardFrame} onKeyDown={onCardKeys}>
      <span className={styles.stand}>
        <span className={styles.volume}>
          <Cover book={book} />
          {locked && (
            <span className={styles.seal} aria-hidden="true">
              <Lock size={15} />
            </span>
          )}
          {p?.finished && (
            <span className={styles.seal} data-done aria-hidden="true">
              <Check size={15} strokeWidth={2.6} />
            </span>
          )}
          {p && !p.finished && p.percent > 0 && (
            <span className={styles.bar} aria-hidden="true">
              <span style={{ transform: `scaleX(${Math.max(0.02, p.percent)})` }} />
            </span>
          )}
        </span>
      </span>
      <span className={styles.cardTitle}>{book.title || t.books.untitled}</span>
      <span className={styles.cardSub}>{series && book.series?.index != null ? t.books.volume(String(book.series.index)) : names(book.authors)}</span>
    </Link>
  )
}

/** A book being read: one press opens it where it was left. */
export function ReadingCard({ book }: { book: ApiBook }) {
  const p = book.progress?.percent ?? 0
  return (
    <Link to={readerPath(book.id)} className={styles.now} aria-label={`${t.books.page.resume} : ${book.title}, ${t.books.percent(percentText(p))}`} {...cardFrame} onKeyDown={onCardKeys}>
      <span className={styles.nowCover}>
        <Cover book={book} eager />
      </span>
      <span className={styles.nowText}>
        <b>{book.title}</b>
        <span>{names(book.authors)}</span>
        <span className={styles.nowBar} aria-hidden="true">
          <span style={{ transform: `scaleX(${Math.max(0.02, p)})` }} />
        </span>
        <small className="tabular">{t.books.percent(percentText(p))}</small>
      </span>
    </Link>
  )
}

/** An author or a series: the first covers, fanned as on a table. */
export function GroupCard({ group, to }: { group: BookGroup; to: string }) {
  const done = group.finished > 0 ? t.books.groupDone(group.finished, group.books) : ''
  return (
    <Link to={to} viewTransition className={styles.group} aria-label={[group.name, group.author, t.books.summary(group.books), done].filter(Boolean).join(', ')} {...cardFrame} onKeyDown={onCardKeys}>
      <span className={styles.fan} data-n={Math.min(3, group.book_ids.length)} aria-hidden="true">
        {group.book_ids.slice(0, 3).map((id) => (
          <FanCover key={id} id={id} name={group.name} />
        ))}
      </span>
      <span className={styles.cardTitle}>{group.name}</span>
      <span className={styles.cardSub}>{[group.author, t.books.summary(group.books)].filter(Boolean).join(' · ')}</span>
      {done && <span className={styles.cardSub}>{done}</span>}
    </Link>
  )
}

const FanCover = ({ id, name }: { id: string; name: string }) => (
  <span className={styles.fanItem}>
    <Cover book={{ id, title: name, authors: [], cover_url: coverOf(id) }} />
  </span>
)
