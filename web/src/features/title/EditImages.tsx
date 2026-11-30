import { Check, Lock, RotateCcw, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { CSSProperties } from 'react'
import { catalogResource } from '../../api/resources/catalog'
import { errorText } from '../../api/errors'
import { invalidate } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Segmented } from '../../design/primitives/Segmented'
import { Skeleton } from '../../design/primitives/Skeleton'
import { toast } from '../../design/primitives/toast'
import { api } from '../../lib/api'
import { titleResource } from '../../lib/library'
import { languageName, t } from '../../i18n'
import styles from './EditImages.module.css'

/*
 * "Changer les images" (lot F6), for an administrator: the provider's images
 * for this title (GET /admin/items/{id}/images, 40 at most per kind), the one
 * shown marked. A choice is locked (PUT …/artwork/{kind}): matching again
 * keeps it. "Revenir au choix automatique" gives it back (DELETE).
 */

type Kind = 'poster' | 'backdrop' | 'logo'
type Image = { kind: Kind; path: string; url: string; language?: string; width?: number; height?: number; selected: boolean; locked: boolean }

const kinds: Kind[] = ['poster', 'backdrop', 'logo']

/** A provider image through the server (admin only), at the size it is shown. */
const sized = (url: string, w: number) => `${url}${url.includes('?') ? '&' : '?'}w=${w}`

const imageLanguage = (l?: string) => (!l ? t.title.images.noText : languageName(l))

export function EditImages({ id, onClose }: { id: string; onClose: () => void }) {
  const [kind, setKind] = useState<Kind>('poster')
  const [images, setImages] = useState<Image[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState<string | null>(null)
  const [k, setK] = useState(0)

  useEffect(() => {
    let alive = true
    api<{ items: Image[] }>(`/api/v1/admin/items/${encodeURIComponent(id)}/images`).then(
      (r) => alive && setImages(r.items ?? []),
      (e) => alive && (setError(errorText(e, 'catalog')), setImages([])),
    )
    return () => {
      alive = false
    }
  }, [id, k])

  const shown = (images ?? []).filter((i) => i.kind === kind)
  const locked = shown.some((i) => i.locked)

  const after = (text: string) => {
    invalidate(titleResource)
    invalidate(catalogResource)
    toast(text)
    setBusy(null)
    setK((n) => n + 1)
  }
  const choose = async (img: Image) => {
    if (img.selected && img.locked) return
    setBusy(img.path)
    setError('')
    try {
      await api(`/api/v1/admin/items/${encodeURIComponent(id)}/artwork/${kind}`, { method: 'PUT', body: { path: img.path } })
      after(t.title.images.chosen[kind])
    } catch (e) {
      setError(errorText(e, 'catalog'))
      setBusy(null)
    }
  }
  const automatic = async () => {
    setBusy('auto')
    setError('')
    try {
      await api(`/api/v1/admin/items/${encodeURIComponent(id)}/artwork/${kind}`, { method: 'DELETE' })
      after(t.title.images.backToAuto)
    } catch (e) {
      setError(errorText(e, 'catalog'))
      setBusy(null)
    }
  }

  return (
    <Dialog placement="side" size="wide" labelledBy="edit-images" onClose={onClose}>
      <div className={styles.panel}>
        <header className={styles.head}>
          <div>
            <h2 id="edit-images" className={styles.title}>
              {t.title.images.title}
            </h2>
            <p className={styles.sub}>{t.title.images.sub}</p>
          </div>
          <button className={styles.close} onClick={onClose} aria-label={t.common.close}>
            <X size={18} aria-hidden="true" />
          </button>
        </header>

        <div className={styles.tools}>
          <Segmented
            label={t.title.images.kind}
            value={kind}
            onChange={setKind}
            options={kinds.map((x) => ({ id: x, label: t.title.images.kinds[x], count: images ? images.filter((i) => i.kind === x).length : undefined }))}
          />
          {locked && (
            <Button variant="ghost" size="sm" icon={<RotateCcw size={14} aria-hidden="true" />} busy={busy === 'auto'} disabled={!!busy} onClick={automatic}>
              {t.title.images.auto}
            </Button>
          )}
        </div>
        {error && (
          <p className={styles.error} role="alert">
            {error}
          </p>
        )}

        <div className={styles.body}>
          {!images ? (
            <div className={styles.grid} data-kind={kind} aria-busy="true">
              <Skeleton shape={kind === 'poster' ? 'poster' : 'card'} count={6} />
            </div>
          ) : shown.length === 0 ? (
            !error && <EmptyState icon={X} title={t.title.images.none} text={t.title.images.noneText} />
          ) : (
            <ul className={styles.grid} data-kind={kind} key={kind}>
              {shown.map((img, i) => (
                <li key={img.path} style={{ '--i': Math.min(i, 12) } as CSSProperties}>
                  <button
                    type="button"
                    className={styles.choice}
                    aria-pressed={img.selected}
                    aria-label={t.title.images.choice(t.title.images.kinds[kind], i + 1, imageLanguage(img.language), img.width ? `${img.width} × ${img.height}` : '', img.selected)}
                    disabled={!!busy}
                    onClick={() => choose(img)}
                  >
                    <img src={sized(img.url, kind === 'poster' ? 360 : 720)} alt="" loading="lazy" decoding="async" />
                    <span className={styles.meta}>
                      {imageLanguage(img.language)}
                      {img.width ? ` · ${img.width} px` : ''}
                    </span>
                    {img.selected && (
                      <span className={styles.badge}>
                        {img.locked ? <Lock size={11} aria-hidden="true" /> : <Check size={11} strokeWidth={3} aria-hidden="true" />}
                        {img.locked ? t.title.images.chosenBadge : t.title.images.shownBadge}
                      </span>
                    )}
                    {busy === img.path && <span className={styles.spinner} aria-hidden="true" />}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Dialog>
  )
}
