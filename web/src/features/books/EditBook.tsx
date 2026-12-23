import { ImageUp, RotateCcw } from 'lucide-react'
import { useRef, useState } from 'react'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Field, Select, TextInput } from '../../design/primitives/Field'
import { IconButton } from '../../design/primitives/IconButton'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { booksApi, refreshBooks } from './data'
import type { Book, BookEdit } from './data'
import { Cover } from './parts'
import styles from './Books.module.css'

type Form = { title: string; authors: string; series: string; index: string; language: string; publisher: string; published: string; isbn: string; synopsis: string; subjects: string; age: string }
const pictures = 'image/jpeg,image/png,image/gif' // i18n-ignore: file types
type Reset = NonNullable<BookEdit['reset']>[number]

const formOf = (b: Book): Form => ({
  title: b.title,
  authors: b.authors.map((a) => a.name).join(' ; '),
  series: b.series?.name ?? '',
  index: b.series?.index != null ? String(b.series.index) : '',
  language: b.language,
  publisher: b.publisher,
  published: b.published,
  isbn: b.isbn,
  synopsis: b.synopsis,
  subjects: b.subjects.join(' ; '),
  age: b.age_rating ?? 'unknown',
})
const list = (s: string) => s.split(';').map((x) => x.trim()).filter(Boolean)

/** What changed, and only that: a field left alone goes on following the file. */
function changes(from: Form, to: Form): BookEdit {
  const out: BookEdit = {}
  for (const k of ['title', 'language', 'publisher', 'published', 'isbn', 'synopsis'] as const) if (to[k] !== from[k]) out[k] = to[k]
  if (to.authors !== from.authors) out.authors = list(to.authors)
  if (to.subjects !== from.subjects) out.subjects = list(to.subjects)
  if (to.series !== from.series || to.index !== from.index) {
    out.series = to.series
    const n = Number(to.index.replace(',', '.'))
    if (to.index.trim() && Number.isFinite(n)) out.series_index = n
  }
  if (to.age !== from.age) out.age_rating = to.age as BookEdit['age_rating']
  return out
}

/** The details, corrected by hand (an administrator, or the owner of the space). */
export function EditBook({ book, onClose }: { book: Book; onClose: () => void }) {
  const te = t.books.edit
  const [base, setBase] = useState(book)
  const [form, setForm] = useState(() => formOf(book))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const picture = useRef<HTMLInputElement>(null)
  const set = (k: keyof Form) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }))

  const run = (job: Promise<Book | void>, failed: string, done?: () => void) => {
    setBusy(true)
    setError('')
    job
      .then(async (b) => {
        const now = b ?? (await booksApi.get(book.id))
        // What is still being typed stays; the rest follows.
        setForm((f) => {
          const was = formOf(base)
          const is = formOf(now)
          return Object.fromEntries(Object.keys(f).map((k) => [k, f[k as keyof Form] === was[k as keyof Form] ? is[k as keyof Form] : f[k as keyof Form]])) as Form
        })
        setBase(now)
        refreshBooks()
        done?.()
      })
      .catch(() => setError(failed))
      .finally(() => setBusy(false))
  }

  /** Gives a corrected field back to the file. */
  const back = (name: Reset, label: string) =>
    base.corrected.includes(name) ? (
      <IconButton type="button" size="sm" label={te.reset(label)} disabled={busy} onClick={() => run(booksApi.edit(book.id, { reset: [name] }), te.failed)}>
        <RotateCcw size={14} aria-hidden="true" />
      </IconButton>
    ) : null
  const field = (k: Exclude<keyof Form, 'age' | 'synopsis' | 'index'>, hint?: string) => (
    <div className={styles.editRow}>
      <Field label={te.fields[k]} hint={hint}>
        <TextInput value={form[k]} onChange={set(k)} required={k === 'title'} />
      </Field>
      {back(k, te.fields[k])}
    </div>
  )

  return (
    <Dialog labelledBy="book-edit" onClose={onClose} placement="side" size="wide" dismissable={!busy}>
      <form
        className={styles.edit}
        onSubmit={(e) => {
          e.preventDefault()
          run(booksApi.edit(book.id, changes(formOf(base), form)), te.failed, () => {
            toast(te.saved)
            onClose()
          })
        }}
      >
        <h2 id="book-edit">{te.title}</h2>
        <p className={styles.note}>{te.hint}</p>
        <div className={styles.editCover}>
          <span className={styles.editCoverBox}>
            <Cover book={base} />
          </span>
          <div>
            <Button type="button" variant="secondary" size="sm" icon={<ImageUp size={15} />} disabled={busy} onClick={() => picture.current?.click()}>
              {te.chooseCover}
            </Button>
            {base.cover_source === 'manual' && (
              <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => run(booksApi.resetCover(book.id), te.failed)}>
                {te.resetCover}
              </Button>
            )}
            <input
              ref={picture}
              type="file"
              hidden
              accept={pictures}
              aria-label={te.chooseCover}
              onChange={(e) => {
                const f = e.target.files?.[0]
                e.target.value = ''
                if (f) run(booksApi.setCover(book.id, f), te.coverFailed)
              }}
            />
          </div>
        </div>
        {field('title')}
        {field('authors', te.authorsHint)}
        <div className={styles.editPair}>
          {field('series')}
          <Field label={te.fields.index}>
            <TextInput value={form.index} onChange={set('index')} inputMode="decimal" />
          </Field>
        </div>
        <div className={styles.editPair}>
          {field('publisher')}
          {field('published', te.publishedHint)}
        </div>
        <div className={styles.editPair}>
          {field('language')}
          {field('isbn')}
        </div>
        {field('subjects', te.authorsHint)}
        <Field label={te.fields.age} hint={te.ageHint}>
          <Select value={form.age} onChange={set('age')}>
            <option value="unknown">{te.ageUnknown}</option>
            {['all', '10', '12', '16', '18'].map((a) => (
              <option key={a} value={a}>
                {t.books.page.ages[a]}
              </option>
            ))}
          </Select>
        </Field>
        <div className={styles.editRow}>
          <label className={styles.long}>
            <span>{te.fields.synopsis}</span>
            <textarea value={form.synopsis} onChange={set('synopsis')} rows={7} maxLength={10000} />
          </label>
          {back('synopsis', te.fields.synopsis)}
        </div>
        {error && (
          <p className={styles.error} role="alert">
            {error}
          </p>
        )}
        <footer className={styles.editFoot}>
          <Button type="button" variant="secondary" onClick={onClose} disabled={busy}>
            {t.common.cancel}
          </Button>
          <Button variant="contrast" busy={busy}>
            {te.save}
          </Button>
        </footer>
      </form>
    </Dialog>
  )
}
