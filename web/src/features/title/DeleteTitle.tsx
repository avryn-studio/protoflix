import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { catalogResource } from '../../api/resources/catalog'
import { errorText } from '../../api/errors'
import { invalidate } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Dialog } from '../../design/primitives/Dialog'
import { toast } from '../../design/primitives/toast'
import { api } from '../../lib/api'
import { titleResource } from '../../lib/library'
import { t } from '../../i18n'
import styles from './DeleteTitle.module.css'

/**
 * Deleting a film from the server, for an administrator: DELETE /admin/items/{id}.
 * The files leave the disk, which cannot be undone: asked first, « Annuler » focused.
 */
export function DeleteTitle({ id, name, onClose }: { id: string; name: string; onClose: () => void }) {
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const remove = async () => {
    setBusy(true)
    setError('')
    try {
      await api(`/api/v1/admin/items/${encodeURIComponent(id)}`, { method: 'DELETE', headers: { 'X-Confirm-Delete': 'item' } }) // i18n-ignore: confirmation word
      invalidate(titleResource)
      invalidate(catalogResource)
      toast(t.title.remove.removed(name))
      navigate('/films', { replace: true })
    } catch (e) {
      setError(errorText(e, 'general'))
      setBusy(false)
    }
  }

  return (
    <Dialog labelledBy="delete-title" onClose={() => !busy && onClose()} dismissable={!busy}>
      <div className={styles.confirm}>
        <h2 id="delete-title">{t.title.remove.title(name)}</h2>
        <p>{t.title.remove.text}</p>
        {error && (
          <p role="alert" className={styles.error}>
            {error}
          </p>
        )}
        <footer>
          <Button variant="secondary" size="md" onClick={onClose} disabled={busy} autoFocus>
            {t.common.cancel}
          </Button>
          <Button variant="danger" size="md" onClick={remove} busy={busy}>
            {t.title.remove.confirm}
          </Button>
        </footer>
      </div>
    </Dialog>
  )
}
