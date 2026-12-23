import { ArrowLeft, BookOpen, Check, FileDown, FileText, Languages, Lock, Pencil, RotateCcw, Trash2, TriangleAlert } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Shelf } from '../../components/Shelf'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { EmptyState } from '../../design/primitives/EmptyState'
import { PageLoading } from '../../design/primitives/PageLoading'
import { buttonClass } from '../../design/primitives/buttonClass'
import { toast } from '../../design/primitives/toast'
import { useResource, useResourceIf } from '../../api/store'
import { readerPath } from '../../lib/books'
import { useAmbient } from '../../lib/ambient'
import { usePageTitle } from '../../lib/title'
import { formatBytes, formatDate, languageName, normLanguage, t } from '../../i18n'
import { bookResource, booksApi, booksResource, percentText, readable, refreshBooks } from './data'
import type { Book, BookFile } from './data'
import { asRead, inLanguage, isTranslation, translated, translationsResource } from './translated'
import { Translations } from './Translations'
import { EditBook } from './EditBook'
import { BookCard, Cover } from './parts'
import { useCoverTone } from './tone'
import styles from './Books.module.css'

export function BookPage() {
  const { id = '' } = useParams()
  const snap = useResource(bookResource, id)
  usePageTitle(snap.data?.title)
  if (!snap.data)
    return (
      <div className={styles.page}>
        {snap.status === 'error' ? (
          <EmptyState icon={BookOpen} title={t.books.page.notFound} action={<Link to="/livres" viewTransition className={buttonClass('secondary')}>{t.books.backTo}</Link>} />
        ) : (
          <PageLoading shape="list" />
        )}
      </div>
    )
  return <Sheet key={id} book={snap.data} />
}

/** « 1870 », or the whole date when it is known. */
function published(s: string) {
  if (s.length < 10) return s.length === 7 ? formatDate(`${s}-15T12:00:00Z`, { month: 'long', year: 'numeric' }) : s
  return formatDate(`${s}T12:00:00Z`)
}

function fileNote(f: BookFile) {
  if (f.state === 'protected') return t.books.page.lockedFile(t.books.page.schemes[f.problem] ?? t.books.page.schemes.unknown)
  if (f.state === 'unreadable') return t.books.page.brokenFile
  const parts = [f.pages ? (f.format === 'pdf' ? t.books.page.pages(f.pages) : t.books.page.chapters(f.pages)) : '', f.problem === 'password' ? t.books.page.passwordFile : '']
  return parts.filter(Boolean).join(', ')
}

function Sheet({ book }: { book: Book }) {
  const tb = t.books
  const tp = tb.page
  const navigate = useNavigate()
  const tone = useCoverTone(book.cover_url)
  useAmbient(tone)
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [busy, setBusy] = useState(false)
  const [saving, setSaving] = useState('')
  const leaving = useRef<AbortController | null>(null)
  useEffect(() => () => leaving.current?.abort(), [])
  const files = readable(book)
  const p = book.progress
  const begun = !!p && !p.finished && p.percent > 0
  const originals = files.filter((f) => !isTranslation(f))
  const first = files.find((f) => f.id === p?.file_id) ?? originals[0]
  const names = useResourceIf(translated(book), translationsResource, book.id).data?.items
  const tongue = (f: BookFile) => names?.find((x) => x.id === f.id)?.language ?? ''
  const spoken = (f: BookFile) => inLanguage(tongue(f))
  // The other texts of the book: its other format, its translations (ADR 0076), or back to the original.
  const others = files.filter((f) => f !== first && (isTranslation(f) || !first || isTranslation(first) || f.format !== first.format))
  const openAt = (f?: BookFile) => (f && translated(book) ? `${readerPath(book.id)}?fichier=${encodeURIComponent(f.id)}` : readerPath(book.id))
  const nameOf = (f: BookFile) =>
    isTranslation(f) ? (tongue(f) === asRead ? t.books.translation.readAsRead : t.books.translation.read(spoken(f))) : first && isTranslation(first) && originals.length === 1 ? t.books.translation.readOriginal : f.format === 'pdf' ? tp.readPdf : tp.readEpub
  const locked = files.length === 0 && book.files.some((f) => f.state === 'protected')
  const author = book.authors[0]

  const mark = (done: boolean) => {
    setBusy(true)
    ;(done ? booksApi.saveProgress(book.id, { place: p?.place ?? 0, offset: p?.offset ?? 0, percent: 1, finished: true, file_id: p?.file_id ?? first?.id ?? null }) : booksApi.clearProgress(book.id))
      .then(() => {
        toast(done ? tp.marked : tp.unmarked)
        refreshBooks()
      })
      .catch(() => toast(tb.loadFailed))
      .finally(() => setBusy(false))
  }
  const made = names ? files.filter(isTranslation) : []
  const save = (f: BookFile) => {
    const stop = (leaving.current = new AbortController())
    setSaving(f.id)
    toast(t.books.translation.pdfMaking)
    import('./savePdf')
      .then((m) => m.savePdf({ id: book.id, title: `${book.title} (${tongue(f) === asRead ? t.books.translation.pdfRead : spoken(f)})` }, f.id, tongue(f) === asRead ? (book.language ?? undefined) : (normLanguage(tongue(f)) ?? undefined), stop.signal, () => toast(t.books.translation.pdfHow, { ms: 12_000 })))
      .catch(() => stop.signal.aborted || toast(t.books.translation.pdfFailed))
      .finally(() => stop.signal.aborted || setSaving(''))
  }
  const remove = () => {
    setBusy(true)
    booksApi
      .remove(book.id)
      .then(() => {
        toast(tp.removed(book.title))
        refreshBooks()
        void navigate('/ma-bibliotheque')
      })
      .catch(() => {
        toast(tp.removeFailed)
        setBusy(false)
      })
  }

  const facts: [string, string][] = (
    [
      [tp.publisher, book.publisher],
      [tp.published, book.published && published(book.published)],
      [tp.language, book.language && languageName(book.language)],
      [tp.age, book.age_rating ? tp.ages[book.age_rating] : ''],
      [tp.isbn, book.isbn],
      [tp.subjects, book.subjects.join(', ')],
    ] as [string, string][]
  ).filter(([, v]) => v)

  return (
    <div className={styles.page} data-tone={tone ? '' : undefined}>
      <Link to={book.own ? '/ma-bibliotheque' : '/livres'} viewTransition className={styles.back}>
        <ArrowLeft size={17} aria-hidden="true" /> {book.own ? t.shell.nav.myLibrary : tb.backTo}
      </Link>
      <article className={styles.sheet} aria-labelledby="book-title">
        <div className={styles.object}>
          <span role="img" aria-label={tb.cover(book.title)} className={styles.objectBox}>
            <Cover book={book} eager className={styles.objectCover} />
          </span>
        </div>
        <div className={styles.sheetBody}>
          <h1 id="book-title" className={styles.bookTitle} lang={book.language || undefined}>
            {book.title || tb.untitled}
          </h1>
          <p className={styles.byline}>
            {book.authors.length
              ? book.authors.map((a, i) => (
                  <span key={a.key}>
                    {i > 0 && ', '}
                    <Link to={`/livres?auteur=${encodeURIComponent(a.key)}`} viewTransition className={styles.link}>
                      {a.name}
                    </Link>
                  </span>
                ))
              : tb.unknownAuthor}
          </p>
          {book.series && (
            <p className={styles.seriesLine}>
              <Link to={`/livres?serie=${encodeURIComponent(book.series.key)}`} viewTransition className={styles.link}>
                {book.series.name}
              </Link>
              {book.series.index != null && `, ${tb.volume(String(book.series.index))}`}
            </p>
          )}

          {files.length === 0 ? (
            <div className={styles.closed} data-kind={locked ? 'locked' : 'broken'}>
              {locked ? <Lock size={20} aria-hidden="true" /> : <TriangleAlert size={20} aria-hidden="true" />}
              <div>
                <b>{locked ? tp.protectedTitle : tp.unreadableTitle}</b>
                <p>{locked ? tp.protectedText : book.files[0]?.problem === 'too_large' ? tp.tooLargeText : tp.unreadableText}</p>
              </div>
            </div>
          ) : (
            <>
              {p && (
                <div className={styles.standing}>
                  <span className={styles.nowBar} role="progressbar" aria-label={tb.reader.position} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(p.percent * 100)}>
                    <span style={{ transform: `scaleX(${p.finished ? 1 : Math.max(0.01, p.percent)})` }} />
                  </span>
                  <span className="tabular">{p.finished ? tb.finished : tb.percent(percentText(p.percent))}</span>
                </div>
              )}
              <div className={styles.actions}>
                <Link to={openAt(first)} className={buttonClass('contrast', 'lg')} autoFocus={false}>
                  <BookOpen size={19} aria-hidden="true" />
                  {begun ? tp.resume : p?.finished ? tp.again : tp.read}
                </Link>
                {begun && (
                  <Link to={`${openAt(first)}${translated(book) ? '&' : '?'}debut=1`} className={buttonClass('secondary', 'lg')}>
                    <RotateCcw size={17} aria-hidden="true" />
                    {tp.restart}
                  </Link>
                )}
                {others
                  .filter((f) => !isTranslation(f) || names)
                  .map((f) => (
                    <Link key={f.id} to={`${readerPath(book.id)}?fichier=${encodeURIComponent(f.id)}`} className={buttonClass('secondary', 'lg')}>
                      {isTranslation(f) ? <Languages size={17} aria-hidden="true" /> : <FileText size={17} aria-hidden="true" />}
                      {nameOf(f)}
                    </Link>
                  ))}
              </div>
            </>
          )}
          <div className={styles.minor}>
            {files.length > 0 && (
              <Button variant="ghost" size="sm" icon={<Check size={16} />} disabled={busy} onClick={() => mark(!p?.finished)}>
                {p?.finished ? tp.markUnread : tp.markRead}
              </Button>
            )}
            {made.map((f) => (
              <Button key={f.id} variant="ghost" size="sm" icon={<FileDown size={16} />} busy={saving === f.id} disabled={!!saving} onClick={() => save(f)}>
                {made.length === 1 ? t.books.translation.savePdf : tongue(f) === asRead ? t.books.translation.savePdfRead : t.books.translation.savePdfIn(spoken(f))}
              </Button>
            ))}
            {book.can_edit && (
              <Button variant="ghost" size="sm" icon={<Pencil size={15} />} onClick={() => setEditing(true)}>
                {tp.edit}
              </Button>
            )}
            {book.own && (
              <Button variant="ghost" size="sm" icon={<Trash2 size={15} />} onClick={() => setRemoving(true)}>
                {tp.remove}
              </Button>
            )}
          </div>

          {book.synopsis && <Synopsis text={book.synopsis} lang={book.language} />}

          <section className={styles.details} aria-labelledby="book-details">
            <h2 id="book-details" className={styles.h2}>
              {tp.details}
            </h2>
            <dl className={styles.facts}>
              {facts.map(([k, v]) => (
                <div key={k}>
                  <dt>{k}</dt>
                  <dd>{v}</dd>
                </div>
              ))}
              <div>
                <dt>{tp.files}</dt>
                <dd>
                  {book.files.map((f) => (
                    <span key={f.id} className={styles.file}>
                      {f.format.toUpperCase()}, {formatBytes(f.size_bytes)}
                      {fileNote(f) && `, ${fileNote(f)}`}
                      {isTranslation(f) && names && `, ${tongue(f) === asRead ? t.books.translation.fileAsRead : t.books.translation.file(spoken(f))}`}
                      {f.path && !isTranslation(f) && <small>{f.path}</small>}
                    </span>
                  ))}
                </dd>
              </div>
            </dl>
          </section>

          <Translations book={book} />
        </div>
      </article>

      {!book.own && book.series && <Beside query={{ series: book.series.key, sort: 'series' }} not={book.id} title={tp.inSeries(book.series.name)} to={`/livres?serie=${encodeURIComponent(book.series.key)}`} series />}
      {!book.own && author && <Beside query={{ author: author.key }} not={book.id} without={book.series?.key} title={tp.sameAuthor(author.name)} to={`/livres?auteur=${encodeURIComponent(author.key)}`} />}

      {editing && <EditBook book={book} onClose={() => setEditing(false)} />}
      {removing && (
        <Dialog labelledBy="book-remove" onClose={() => !busy && setRemoving(false)} dismissable={!busy}>
          <div className={styles.confirm}>
            <h2 id="book-remove">{tp.removeTitle(book.title)}</h2>
            <p>{tp.removeText}</p>
            <footer>
              <Button variant="secondary" onClick={() => setRemoving(false)} disabled={busy} autoFocus>
                {t.common.cancel}
              </Button>
              <Button variant="danger" onClick={remove} busy={busy}>
                {tp.remove}
              </Button>
            </footer>
          </div>
        </Dialog>
      )}
    </div>
  )
}

/** The summary, five lines of it until one asks for the rest. */
function Synopsis({ text, lang }: { text: string; lang: string }) {
  const [open, setOpen] = useState(false)
  const [long, setLong] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = box.current
    if (el) setLong(el.scrollHeight > el.clientHeight + 4)
  }, [text])
  return (
    <section className={styles.about} aria-labelledby="book-about">
      <h2 id="book-about" className={styles.h2}>
        {t.books.page.about}
      </h2>
      <div ref={box} className={styles.synopsis} data-open={open || undefined} lang={lang || undefined}>
        {text.split(/\n+/).map((x, i) => (
          <p key={i}>{x}</p>
        ))}
      </div>
      {long && (
        <button type="button" className={styles.link} aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? t.books.page.showLess : t.books.page.showMore}
        </button>
      )}
    </section>
  )
}

/** Other books of the series or the author; nothing when there is none. */
function Beside({ query, not, without, title, to, series }: { query: { series?: string; author?: string; sort?: string }; not: string; without?: string; title: string; to: string; series?: boolean }) {
  const items = (useResourceIf(true, booksResource, JSON.stringify({ limit: 30, ...query })).data?.items ?? []).filter((b) => b.id !== not && (!without || b.series?.key !== without))
  if (items.length === 0) return null
  return (
    <div className={styles.beside} style={{ '--i': 1 } as CSSProperties}>
      <Shelf title={title} to={to} columns={10} minItemWidth={130}>
        {items.map((b) => (
          <BookCard key={b.id} book={b} series={series} />
        ))}
      </Shelf>
    </div>
  )
}

