import { Languages, Trash2, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { invalidate, put, useResourceIf } from '../../api/store'
import { getLocale, t as i18n } from '../../i18n'
import { titleResource } from '../../lib/library'
import type { ServerTitleDetail } from '../../lib/library'
import { useServerSession } from '../../lib/serverSession'
import { aiError, aiReason, formatDollars, translationsApi, translationsResource } from '../../lib/subtitleTranslation'
import type { TranslationAsk, TranslationItem, Translations } from '../../lib/subtitleTranslation'
import styles from './TitlePage.module.css'

/*
 * Subtitles translated by a model (ADR 0069): the lines are looked for on the
 * server, the administrator sees how many and what they should cost, and only
 * their yes sends them. A film, an episode, or a whole season.
 */

const languages = ['fr', 'en', 'es', 'de', 'it', 'pt', 'nl', 'pl', 'ja', 'ko', 'zh', 'ar', 'ru', 'tr'] // i18n-ignore: language codes

const moving = (x: TranslationItem) => x.job?.status === 'preparing' || x.job?.status === 'translating'

export function SubtitleTranslation({ t }: { t: ServerTitleDetail }) {
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  const tx = i18n.server.translation.page
  const seasons = Object.entries(t.server.seasons ?? {}).map(([n, id]) => ({ n: Number(n), id }))
  const [season, setSeason] = useState(seasons[0]?.n ?? 0)
  const [episode, setEpisode] = useState('')
  const target = t.seasons ? episode || t.server.seasons?.[season] || '' : t.id
  const data = useResourceIf(admin && !!target, translationsResource, target).data
  // Once shown, it stays while another season or episode is read.
  const [shown, setShown] = useState(false)
  // Nothing to offer while the function is off, unless something was made before.
  const worth = !!data && (data.setup.ready || data.items.some((x) => x.job || x.tracks.length))
  if (worth && !shown) setShown(true)
  if (!admin || !(worth || shown)) return null

  return (
    <section className={styles.section} aria-labelledby="translation-title">
      <header className={styles.sectionHead}>
        <h2 id="translation-title">{tx.title}</h2>
        <span className={styles.sectionNote}>{tx.note}</span>
      </header>
      {t.seasons && (
        <div className={styles.subsForm}>
          <label className={styles.subsPick}>
            <span>{tx.season}</span>
            <select
              value={season}
              onChange={(e) => {
                setSeason(Number(e.target.value))
                setEpisode('')
              }}
            >
              {seasons.map((s) => (
                <option key={s.id} value={s.n}>
                  {s.n}
                </option>
              ))}
            </select>
          </label>
          <label className={styles.subsPick}>
            <span>{tx.episode}</span>
            <select value={episode} onChange={(e) => setEpisode(e.target.value)}>
              <option value="">{tx.wholeSeason}</option>
              {t.seasons
                .find((s) => s.n === season)
                ?.episodes.map((e) => (
                  <option key={e.n} value={t.server.episodes[`${season}-${e.n}`]}>
                    {i18n.title.subtitles.episode(season, e.n, e.title)}
                  </option>
                ))}
            </select>
          </label>
        </div>
      )}
      {data && <Work key={target} id={target} data={data} />}
    </section>
  )
}

const refresh = () => invalidate(translationsResource)

function Work({ id, data }: { id: string; data: Translations }) {
  const tx = i18n.server.translation.page
  const name = i18n.title.subtitles.language
  const { setup, items } = data
  const one = items.length === 1 ? items[0] : undefined
  const [source, setSource] = useState('burned') // i18n-ignore: a source's kind
  const [language, setLanguage] = useState(() => (getLocale().startsWith('en') ? 'en' : 'fr'))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const live = items.some(moving)

  // While the server works, its progress is read again; a page left in the background asks nothing.
  useEffect(() => {
    if (!live) return
    const timer = window.setInterval(() => {
      if (!document.hidden) refresh()
    }, 3000)
    return () => window.clearInterval(timer)
  }, [live])
  // A track just made, or removed, changes the title's own sheet.
  const made = items.reduce((n, x) => n + x.tracks.length, 0)
  const known = useRef(made)
  useEffect(() => {
    if (made === known.current) return
    known.current = made
    invalidate(titleResource)
  }, [made])

  const run = (fn: () => Promise<unknown>) => {
    setBusy(true)
    setError('')
    fn()
      .then((out) => (out && typeof out === 'object' && 'items' in out ? put(translationsResource, [id], out as Translations) : refresh()))
      .catch((e) => setError(aiError(e)))
      .finally(() => setBusy(false))
  }

  // One film or episode: its very tracks. A season: the languages its episodes have.
  const tracks = one
    ? one.sources
        .filter((s) => s.kind !== 'burned')
        .map((s) => ({ value: `track:${s.track_id}`, label: `${name(s.language ?? 'und')}${s.label ? ` (${s.label})` : ''}${s.kind === 'picture' ? tx.pictures : ''}` }))
    : [...new Set(items.flatMap((x) => x.sources.flatMap((s) => (s.kind !== 'burned' && s.language ? [s.language] : []))))].map((l) => ({ value: `from:${l}`, label: name(l) }))
  const ask = (): TranslationAsk => {
    const [kind, value] = [source.slice(0, source.indexOf(':')), source.slice(source.indexOf(':') + 1)]
    if (kind === 'track') return { source: 'track', track_id: value, language }
    if (kind === 'from') return { source: 'track', from: value, language }
    return { source: 'burned', language }
  }

  // What a yes would send: the titles ready, and those stopped on the way.
  const ready = items.flatMap((x) => (x.job && x.job.lines > 0 && (x.job.status === 'ready' || x.job.status === 'failed') ? [x.job] : []))
  const lines = ready.reduce((n, j) => n + j.lines - j.done, 0)
  const priced = ready.every((j) => j.estimate_usd !== undefined)
  const dollars = ready.reduce((n, j) => n + (j.estimate_usd ?? 0) * (1 - j.done / j.lines), 0)
  const label = (x: TranslationItem) => (x.episode ? i18n.title.subtitles.episode(x.season ?? 0, x.episode, x.title) : '')
  const said = (...words: string[]) => words.filter(Boolean).join(' · ')

  return (
    <>
      {setup.ready && (
        <>
          <div className={styles.subsForm}>
            <label className={styles.subsPick}>
              <span>{tx.source}</span>
              <select value={source} onChange={(e) => setSource(e.target.value)}>
                <option value="burned">{tx.burned}</option>
                {tracks.map((s) => (
                  <option key={s.value} value={s.value}>
                    {s.label}
                  </option>
                ))}
              </select>
            </label>
            <label className={styles.subsPick}>
              <span>{tx.into}</span>
              <select value={language} onChange={(e) => setLanguage(e.target.value)}>
                {languages.map((l) => (
                  <option key={l} value={l}>
                    {name(l)}
                  </option>
                ))}
              </select>
            </label>
            <button type="button" className={styles.subsButton} disabled={busy || live} onClick={() => run(() => translationsApi.prepare(id, ask()))}>
              <Languages size={15} aria-hidden="true" /> {tx.find}
            </button>
          </div>
          <p className={styles.subsNote}>{tx.findNote}</p>
        </>
      )}
      {error && (
        <p className={styles.subsError} role="alert">
          {error}
        </p>
      )}
      <ul className={styles.subsSaved}>
        {items.map((x) => (
          <Rows key={x.item_id} x={x} label={label(x)} said={said} busy={busy} run={run} />
        ))}
      </ul>
      {ready.length > 0 && !live && setup.ready && (
        <>
          <p className={styles.subsNote}>
            {setup.home
              ? tx.staysHome(setup.model)
              : `${tx.leaves(lines, ready.some((j) => j.source !== 'text'), setup.host, setup.model)} ${priced ? tx.estimate(formatDollars(dollars), setup.price_date) : tx.noPrice}`}
          </p>
          <button type="button" className={styles.subsButton} disabled={busy} onClick={() => run(() => translationsApi.start(id, setup.destination))}>
            {setup.home || !priced ? tx.start : tx.startFor(formatDollars(dollars))}
          </button>
        </>
      )}
    </>
  )
}

/** A title's tracks already made, and the work under way or waiting for a yes. */
function Rows({ x, label, said, busy, run }: { x: TranslationItem; label: string; said: (...words: string[]) => string; busy: boolean; run: (fn: () => Promise<unknown>) => void }) {
  const tx = i18n.server.translation.page
  const name = i18n.title.subtitles.language
  const j = x.job
  return (
    <>
      {x.tracks.map((s) => (
        <li key={s.track_id}>
          <Languages size={16} aria-hidden="true" />
          <span>
            {said(label, name(s.language ?? 'und'), tx.byAI, s.forced ? tx.overPicture : '')}
            {j?.status === 'done' && <span className={styles.subsMeta}> {said('', tx.cost(j.lines, j.used_usd ? formatDollars(j.used_usd) : ''), j.unsolved ? tx.unsolved(j.unsolved) : '')}</span>}
          </span>
          <button type="button" className={styles.subsButton} disabled={busy} onClick={() => run(() => translationsApi.removeTrack(x.item_id, s.track_id!))}>
            <Trash2 size={15} aria-hidden="true" /> {i18n.title.subtitles.remove}
          </button>
        </li>
      ))}
      {j && j.status !== 'done' && (
        <li>
          <Languages size={16} aria-hidden="true" />
          <span role="status">{said(label, name(j.language), jobText(j))}</span>
          <button type="button" className={styles.subsButton} disabled={busy} onClick={() => run(() => translationsApi.forget(x.item_id))}>
            <X size={15} aria-hidden="true" /> {moving(x) ? i18n.common.cancel : tx.forget}
          </button>
        </li>
      )}
    </>
  )
}

function jobText(j: NonNullable<TranslationItem['job']>) {
  const tx = i18n.server.translation.page
  const why = j.code ? (aiReason(j.code) ?? tx.stopped) : ''
  switch (j.status) {
    case 'preparing':
      return tx.preparing
    case 'ready':
      return why || tx.found(j.lines)
    case 'translating':
      return [tx.translating(j.done, j.lines), why].filter(Boolean).join(' · ')
    default:
      return why || tx.stopped
  }
}
