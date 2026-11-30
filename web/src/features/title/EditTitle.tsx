import { ExternalLink, Lock, RotateCcw, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { catalogResource } from '../../api/resources/catalog'
import { reviewResource } from '../../api/resources/admin'
import { errorText } from '../../api/errors'
import { invalidate } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { Field, Select, TextInput } from '../../design/primitives/Field'
import { toast } from '../../design/primitives/toast'
import { api } from '../../lib/api'
import { titleResource } from '../../lib/library'
import type { ApiItemDetail } from '../../lib/library'
import { t } from '../../i18n'
import styles from './EditTitle.module.css'

/*
 * "Corriger la fiche" (lot F6), for an administrator: PATCH /admin/items/{id}.
 * Each field sent becomes a manual value, locked: it wins over the NFO files,
 * the metadata provider and the file name, and no scan writes over it.
 * "Revenir à l'automatique" sends null: the field goes back to those sources.
 */

type Form = { title: string; original_title: string; year: string; synopsis: string; genres: string; age_rating: string }
type Key = keyof Form

/** What an administrator reads of a title besides its fields (GET /items/{id}, `admin`). */
type AdminView = { match_state?: 'unmatched' | 'auto' | 'pending_review' | 'manual'; manual_fields?: string[]; external_ids?: Record<string, string> }

/** The server names the minimum age `age_min` in manual_fields, `age_rating` everywhere else. */
const fieldOf = (f: string): Key | null => {
  const k = f === 'age_min' ? 'age_rating' : f
  return k in fromDetail({} as ApiItemDetail) ? (k as Key) : null
}

/** The minimum ages offered, '' for unknown; labels in t.title.edit.ratings. */
const ratings = ['', 'all', '10', '12', '16', '18'] as const

const fromDetail = (d: ApiItemDetail & { age_rating?: string | null }): Form => ({
  title: d.title ?? '',
  original_title: d.original_title ?? '',
  year: d.year ? String(d.year) : '',
  synopsis: d.synopsis ?? '',
  genres: (d.genres ?? []).join(', '),
  age_rating: d.age_rating ?? '',
})

/** What the server receives for one field: its value, or null to go back to the automatic one. */
function valueOf(k: Key, f: Form): unknown {
  switch (k) {
    case 'year':
      return Number(f.year)
    case 'genres':
      return f.genres
        .split(',')
        .map((g) => g.trim())
        .filter(Boolean)
    case 'age_rating':
      return f.age_rating || null
    default:
      return f[k].trim()
  }
}

export function EditTitle({ id, kind, onClose }: { id: string; kind: 'movie' | 'series'; onClose: () => void }) {
  const matchKind = kind === 'series' ? 'tv' : 'movie'
  const [initial, setInitial] = useState<Form | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [reset, setReset] = useState<Set<Key>>(() => new Set())
  const [admin, setAdmin] = useState<AdminView | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let alive = true
    api<ApiItemDetail & { admin?: AdminView }>(`/api/v1/items/${encodeURIComponent(id)}`).then(
      (d) => {
        if (!alive) return
        setInitial(fromDetail(d))
        setForm(fromDetail(d))
        setAdmin(d.admin ?? null)
      },
      (e) => alive && setError(errorText(e, 'general')),
    )
    return () => {
      alive = false
    }
  }, [id])

  const set = (k: Key, v: string) => {
    setForm((f) => (f ? { ...f, [k]: v } : f))
    setReset((r) => {
      const n = new Set(r)
      n.delete(k)
      return n
    })
  }
  const toggleReset = (k: Key) =>
    setReset((r) => {
      const n = new Set(r)
      if (n.has(k)) n.delete(k)
      else n.add(k)
      return n
    })

  const changed = form && initial ? (Object.keys(form) as Key[]).filter((k) => form[k].trim() !== initial[k].trim() && !reset.has(k)) : []
  const year = Number(form?.year)
  const yearBad = !!form?.year && (!Number.isInteger(year) || year < 1880 || year > 2200)
  const titleBad = !!form && !form.title.trim() && !reset.has('title')
  const canSave = (changed.length > 0 || reset.size > 0) && !yearBad && !titleBad && !busy

  const save = async () => {
    if (!form || !canSave) return
    const patch: Record<string, unknown> = {}
    for (const k of changed) patch[k] = valueOf(k, form)
    for (const k of reset) patch[k] = null
    setBusy(true)
    setError('')
    try {
      await api(`/api/v1/admin/items/${encodeURIComponent(id)}`, { method: 'PATCH', body: patch })
      invalidate(titleResource)
      invalidate(catalogResource)
      invalidate(reviewResource)
      toast(t.title.edit.saved)
      onClose()
    } catch (e) {
      setError(errorText(e, 'general'))
      setBusy(false)
    }
  }

  // Fields corrected by hand: marked, and only they can go back to the automatic value.
  // Without the admin view (an older server), every field offers the way back.
  const manual = new Set((admin?.manual_fields ?? []).map(fieldOf).filter((k): k is Key => !!k))
  const canReset = (k: Key) => !admin || manual.has(k)
  const tmdb = admin?.external_ids?.tmdb

  /** A field, with its way back to the automatic value when it was corrected by hand. */
  const field = (k: Key, label: string, control: React.ReactElement<{ id?: string }>, hint?: string) => (
    <div className={styles.row} data-reset={reset.has(k) || undefined}>
      <Field label={label} hint={reset.has(k) ? t.title.edit.willReset : hint}>
        {control}
      </Field>
      {(manual.has(k) || canReset(k)) && (
        <span className={styles.rowFoot}>
          {manual.has(k) && (
            <span className={styles.manual}>
              <Lock size={11} aria-hidden="true" /> {t.title.edit.manual}
            </span>
          )}
          {canReset(k) && (
            <button type="button" className={styles.reset} aria-pressed={reset.has(k)} onClick={() => toggleReset(k)}>
              <RotateCcw size={13} aria-hidden="true" /> {reset.has(k) ? t.title.edit.undoReset : t.title.edit.reset}
            </button>
          )}
        </span>
      )}
    </div>
  )

  return (
    <Dialog placement="side" labelledBy="edit-title" onClose={onClose} dismissable={changed.length === 0 && reset.size === 0}>
      <form
        className={styles.panel}
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <header className={styles.head}>
          <div>
            <h2 id="edit-title" className={styles.title}>
              {t.title.edit.title}
            </h2>
            <p className={styles.sub}>{t.title.edit.sub}</p>
            {admin?.match_state && (
              <p className={styles.match}>
                {t.title.edit.match[admin.match_state]}
                {tmdb && (
                  <>
                    {' · '}
                    <a href={`https://www.themoviedb.org/${matchKind}/${encodeURIComponent(tmdb)}`} target="_blank" rel="noreferrer noopener">
                      {t.title.edit.tmdb(tmdb)} <ExternalLink size={11} aria-hidden="true" />
                    </a>
                  </>
                )}
              </p>
            )}
          </div>
          <button type="button" className={styles.close} onClick={onClose} aria-label={t.common.close}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        {!form ? (
          <p className={styles.loading}>{error || t.title.edit.loading}</p>
        ) : (
          <div className={styles.fields}>
            {field('title', t.title.edit.fields.title, <TextInput value={form.title} onChange={(e) => set('title', e.target.value)} maxLength={300} data-autofocus aria-invalid={titleBad || undefined} />)}
            {field('original_title', t.title.edit.fields.originalTitle, <TextInput value={form.original_title} onChange={(e) => set('original_title', e.target.value)} maxLength={300} />)}
            {field(
              'year',
              t.title.edit.fields.year,
              <TextInput value={form.year} onChange={(e) => set('year', e.target.value)} inputMode="numeric" maxLength={4} aria-invalid={yearBad || undefined} />,
              yearBad ? t.title.edit.yearBad : undefined,
            )}
            {field('genres', t.title.edit.fields.genres, <TextInput value={form.genres} onChange={(e) => set('genres', e.target.value)} />, t.title.edit.genresHint)}
            {field(
              'age_rating',
              t.title.edit.fields.ageRating,
              <Select value={form.age_rating} onChange={(e) => set('age_rating', e.target.value)}>
                {ratings.map((r) => (
                  <option key={r} value={r}>
                    {t.title.edit.ratings[r]}
                  </option>
                ))}
              </Select>,
            )}
            {field('synopsis', t.title.edit.fields.synopsis, <textarea className={styles.textarea} value={form.synopsis} onChange={(e) => set('synopsis', e.target.value)} rows={6} maxLength={10000} />)}
          </div>
        )}

        <footer className={styles.foot}>
          {error && form && (
            <p className={styles.error} role="alert">
              {error}
            </p>
          )}
          <Button type="button" variant="secondary" size="md" onClick={onClose}>
            {t.common.cancel}
          </Button>
          <Button type="submit" variant="contrast" size="md" disabled={!canSave} busy={busy}>
            {t.common.save}
          </Button>
        </footer>
      </form>
    </Dialog>
  )
}
