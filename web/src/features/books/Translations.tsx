import { Languages, Pause, Play, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { invalidate, put, useResourceIf } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Field, Select } from '../../design/primitives/Field'
import { formatNumber, getLocale, languageName, normLanguage, t } from '../../i18n'
import { useServerSession } from '../../lib/serverSession'
import { formatDollars } from '../../lib/subtitleTranslation'
import { readable, refreshBooks } from './data'
import type { Book } from './data'
import { asRead, failure, inLanguage, isTranslation, madeName, reason, targets, translationsApi, translationsResource } from './translated'
import type { Translation, Translations as View } from './translated'
import books from './Books.module.css'
import styles from './Translations.module.css'

/**
 * A book put into another language by a model (ADR 0076), for administrators: the server
 * counts the text without sending any, they see the cost and where it would go, and only
 * their yes starts it.
 */
export function Translations({ book }: { book: Book }) {
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  const originals = readable(book).filter((f) => !isTranslation(f))
  const view = useResourceIf(admin && originals.length > 0, translationsResource, book.id).data
  // Nothing to offer while the module is off, unless something was made before.
  if (!admin || !view?.setup || (!view.setup.ready && view.items.length === 0)) return null
  return <Panel book={book} view={view} setup={view.setup} originals={originals} />
}

function Panel({ book, view, setup, originals }: { book: Book; view: View; setup: NonNullable<View['setup']>; originals: Book['files'] }) {
  const tx = t.books.translation
  const mine = normLanguage(getLocale())
  const [file, setFile] = useState(originals[0].id)
  const [language, setLanguage] = useState(() => {
    const own = targets.find((l) => normLanguage(l) === mine) ?? targets[0]
    return normLanguage(own) === normLanguage(book.language) ? targets.find((l) => l !== own)! : own
  })
  const [pictures, setPictures] = useState(false)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [asked, setAsked] = useState('')
  const [removing, setRemoving] = useState<Translation | null>(null)
  const live = view.items.some((x) => x.status === 'translating')

  // While the server works, its progress is read again; a page left in the background asks nothing.
  useEffect(() => {
    if (!live) return
    const timer = window.setInterval(() => {
      if (!document.hidden) invalidate(translationsResource)
    }, 3000)
    return () => window.clearInterval(timer)
  }, [live])
  // One just done, or removed, is a file more or less of the book.
  const done = view.items.filter((x) => x.status === 'done').length
  const known = useRef(done)
  useEffect(() => {
    if (done === known.current) return
    known.current = done
    refreshBooks()
  }, [done])

  const run = (what: string, fn: () => Promise<View | void>, then?: (v: View | void) => void) => {
    setBusy(what)
    setError('')
    fn()
      .then((v) => {
        if (v) put(translationsResource, [book.id], v)
        else invalidate(translationsResource)
        then?.(v)
      })
      .catch((e: unknown) => {
        setAsked('')
        setError(failure(e))
      })
      .finally(() => setBusy(''))
  }
  /** Counts, sends nothing; then asks. */
  const look = (from: string, to: string, seen: boolean) =>
    run('look', () => translationsApi.prepare(book.id, from, to, seen), (v) => setAsked((v && v.items.find((x) => x.file_id === from && x.language === to)?.id) || ''))

  const one = view.items.find((x) => x.id === asked && x.status === 'ready')
  const pdf = originals.find((f) => f.id === file)?.format === 'pdf'
  const seen = pdf && pictures
  const into = !seen && language === asRead ? targets[0] : language
  const own = one?.language === asRead
  const taken = view.items.some((x) => x.file_id === file && x.language === into && (x.status === 'done' || x.status === 'translating'))
  return (
    <section className={books.details} aria-labelledby="book-translation">
      <h2 id="book-translation" className={books.h2}>
        {tx.title}
      </h2>
      {view.items.length > 0 && (
        <ul className={styles.list}>
          {view.items.map((x) => (
            <Row key={x.id} x={x} busy={!!busy} ready={setup.ready} format={originals.length > 1 ? originals.find((f) => f.id === x.file_id)?.format : undefined} onLook={() => look(x.file_id, x.language, !!x.detail?.pictures)} onStop={() => run('stop', () => translationsApi.stop(book.id, x.id))} onRemove={() => setRemoving(x)} />
          ))}
        </ul>
      )}
      {setup.ready && (
        <>
          <div className={styles.form}>
            {originals.length > 1 && (
              <Field label={tx.from}>
                <Select value={file} onChange={(e) => setFile(e.target.value)}>
                  {originals.map((f) => (
                    <option key={f.id} value={f.id}>
                      {f.format.toUpperCase()}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            {pdf && (
              <Field label={tx.reading}>
                <Select value={seen ? 'pictures' : 'text'} onChange={(e) => setPictures(e.target.value === 'pictures')}>
                  <option value="text">{tx.readingText}</option>
                  <option value="pictures">{tx.readingPictures}</option>
                </Select>
              </Field>
            )}
            <Field label={tx.into}>
              <Select value={into} onChange={(e) => setLanguage(e.target.value)}>
                {seen && <option value={asRead}>{tx.onlyRead}</option>}
                {targets.map((l) => (
                  <option key={l} value={l}>
                    {languageName(l)}
                  </option>
                ))}
              </Select>
            </Field>
            <Button variant="secondary" icon={<Languages size={17} />} busy={busy === 'look'} disabled={!!busy || taken} onClick={() => look(file, into, seen)}>
              {tx.look}
            </Button>
          </div>
          <p className={styles.note}>{seen ? `${tx.lookNote} ${tx.picturesNote}` : pdf ? `${tx.lookNote} ${tx.pdfNote}` : tx.lookNote}</p>
        </>
      )}
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}

      {one?.detail && (
        <Dialog labelledBy="book-translate" onClose={() => !busy && setAsked('')} dismissable={!busy}>
          <div className={books.confirm}>
            <h2 id="book-translate">{own ? tx.askRead(book.title) : tx.askTitle(book.title, inLanguage(one.language))}</h2>
            <p>{setup.home ? tx.home(setup.model) : one.detail.pictures ? tx.leavesPages(setup.host, setup.model) : tx.leaves(setup.host, setup.model)}</p>
            {one.detail.scan && <p>{tx.scanNote}</p>}
            <dl className={styles.count}>
              <div>
                <dt>{tx.volume}</dt>
                <dd>
                  {left(one.detail) > 0
                    ? `${tx.pages(left(one.detail))}${one.detail.pages_read ? `, ${tx.pagesRead(one.detail.pages_read)}` : ''}`
                    : own
                      ? tx.allRead
                      : `${tx.passages(one.detail.passages - one.detail.translated)}, ${one.detail.translated > 0 ? tx.already(one.detail.translated) : tx.letters(formatNumber(one.detail.letters))}`}
                </dd>
              </div>
              <div>
                <dt>{tx.tokens}</dt>
                <dd>{tx.tokensOf(formatNumber(one.detail.estimate.input), formatNumber(one.detail.estimate.output))}</dd>
              </div>
              {!setup.home && (
                <div>
                  <dt>{tx.cost}</dt>
                  <dd>
                    <b>{one.detail.estimate_usd !== undefined ? tx.about(formatDollars(one.detail.estimate_usd)) : tx.noPrice}</b>
                  </dd>
                </div>
              )}
            </dl>
            {left(one.detail) > 0 && <p>{setup.home ? tx.eyesNote : tx.guessNote}</p>}
            <p>{setup.home ? tx.homeNote : one.detail.estimate_usd !== undefined ? tx.costNote(setup.price_date) : tx.limitNote}</p>
            <footer>
              {/* Never disabled as the dialog opens: the focus would fall on the button that spends. */}
              <Button variant="secondary" onClick={() => setAsked('')} disabled={busy === 'start'} autoFocus>
                {t.common.cancel}
              </Button>
              <Button variant="contrast" busy={busy === 'start'} onClick={() => run('start', () => translationsApi.start(book.id, one.id, setup.destination), () => setAsked(''))}>
                {own ? tx.startRead : setup.home || one.detail.estimate_usd === undefined ? tx.start : tx.startFor(formatDollars(one.detail.estimate_usd))}
              </Button>
            </footer>
          </div>
        </Dialog>
      )}
      {removing && (
        <Dialog labelledBy="book-translation-remove" onClose={() => !busy && setRemoving(null)} dismissable={!busy}>
          <div className={books.confirm}>
            <h2 id="book-translation-remove">{removing.language === asRead ? tx.removeReadTitle : tx.removeTitle(inLanguage(removing.language))}</h2>
            <p>{removing.detail?.used.input ? tx.removePaid : tx.removeText}</p>
            <footer>
              <Button variant="secondary" onClick={() => setRemoving(null)} disabled={!!busy} autoFocus>
                {t.common.cancel}
              </Button>
              <Button variant="danger" busy={busy === 'remove'} onClick={() => run('remove', () => translationsApi.remove(book.id, removing.id), () => setRemoving(null))}>
                {tx.remove}
              </Button>
            </footer>
          </div>
        </Dialog>
      )}
    </section>
  )
}

/** Pages still to be looked at. */
const left = (d: NonNullable<Translation['detail']>) => (d.pictures ? Math.max(0, (d.pages ?? 0) - (d.pages_read ?? 0)) : 0)

function Row({ x, busy, ready, format, onLook, onStop, onRemove }: { x: Translation; busy: boolean; ready: boolean; format?: string; onLook: () => void; onStop: () => void; onRemove: () => void }) {
  const tx = t.books.translation
  const d = x.detail
  if (!d) return null
  const own = x.language === asRead
  const read = d.pages ? (d.pages_read ?? 0) / d.pages : 0
  const put = d.passages ? d.translated / d.passages : 0
  const share = own ? read : d.pictures ? (read + put) / 2 : put
  const reading = d.pictures && (own || (left(d) > 0 && !d.translated))
  const seen = [formatNumber(d.pages_read ?? 0), formatNumber(d.pages ?? 0)] as const
  const sofar = reading ? (d.pages_read ? tx.pagesPaused(...seen) : '') : d.translated ? tx.paused(formatNumber(d.translated), formatNumber(d.passages)) : ''
  const used = d.used_usd ? tx.usedFor(formatDollars(d.used_usd)) : ''
  const why = d.code ? (reason(d.code) ?? tx.reasons.ai_failed) : ''
  const said =
    x.status === 'done'
      ? [tx.done, d.model, used, d.kept ? (own ? tx.keptPages(d.kept) : tx.kept(d.kept)) : '']
      : x.status === 'translating'
        ? [reading ? tx.runningPages(...seen) : tx.running(formatNumber(d.translated), formatNumber(d.passages)), used]
        : x.status === 'ready'
          ? [sofar || tx.waiting]
          : [why || tx.reasons.ai_stopped, sofar, used]
  return (
    <li className={styles.row}>
      <div className={styles.what}>
        <b>
          {madeName(x.language)}
          {format && ` (${format.toUpperCase()})`}
        </b>
        <span role="status" className="tabular">
          {said.filter(Boolean).reduce((all, x) => (all ? `${all}${all.endsWith('.') ? ' ' : ' · '}${x}` : x), '')}
        </span>
        {x.status !== 'done' && share > 0 && (
          <span className={books.nowBar} role="progressbar" aria-label={own ? tx.asRead : tx.progress(inLanguage(x.language))} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)}>
            <span style={{ transform: `scaleX(${share})` }} />
          </span>
        )}
      </div>
      <div className={styles.tools}>
        {x.status === 'translating' && (
          <Button variant="ghost" size="sm" icon={<Pause size={15} />} disabled={busy} onClick={onStop}>
            {tx.stop}
          </Button>
        )}
        {ready && x.status !== 'done' && x.status !== 'translating' && (
          <Button variant="secondary" size="sm" icon={<Play size={15} />} disabled={busy} onClick={onLook}>
            {sofar ? tx.resume : tx.review}
          </Button>
        )}
        <Button variant="ghost" size="sm" icon={<Trash2 size={15} />} disabled={busy} onClick={onRemove} aria-label={own ? tx.removeRead : tx.removeOf(inLanguage(x.language))}>
          {tx.remove}
        </Button>
      </div>
    </li>
  )
}
