import { useEffect, useState } from 'react'
import { t } from '../../../i18n'
import { errorText } from '../../../api/errors'
import { studioApi } from './api'
import type { DraftAsset } from './api'
import { assetNameOf } from './model'
import styles from './Studio.module.css'

/*
 * The module's images, for « Image du module »: PNG, JPEG or WebP, 512 KiB at
 * most, checked by the server by their content. They go into the module's package.
 */

export function Images({ draft, onChange }: { draft: string; onChange: () => void }) {
  const ts = t.server.studio.images
  const [list, setList] = useState<DraftAsset[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [round, setRound] = useState(0)
  const load = () => setRound((n) => n + 1)
  useEffect(() => {
    studioApi
      .assets(draft)
      .then((r) => setList(r.assets))
      .catch((e) => setError(errorText(e, 'modules')))
  }, [draft, round])
  const upload = async (files: FileList | null) => {
    if (!files?.length) return
    setBusy(true)
    setError('')
    try {
      for (const f of Array.from(files)) await studioApi.putAsset(draft, assetNameOf(f.name), f)
      load()
      onChange()
    } catch (e) {
      setError(errorText(e, 'modules'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <fieldset className={styles.group}>
      <legend>{ts.title}</legend>
      <p className={styles.help}>{ts.hint}</p>
      {list?.length === 0 && <p className={styles.help}>{ts.none}</p>}
      <ul className={styles.images}>
        {list?.map((a) => (
          <li key={a.name}>
            <img src={a.url} alt="" width={48} height={48} />
            <code>{a.name}</code>
            <span className="tabular">{ts.size(Math.ceil(a.size / 1024))}</span>
            <button
              type="button"
              className={styles.linkButton}
              onClick={() =>
                void studioApi
                  .removeAsset(draft, a.name)
                  .then(() => {
                    load()
                    onChange()
                  })
                  .catch((e) => setError(errorText(e, 'modules')))
              }
            >
              {ts.remove}
            </button>
          </li>
        ))}
      </ul>
      <label className={styles.field}>
        <span>{ts.add}</span>
        {/* i18n-ignore: media types */}
        <input type="file" accept="image/png,image/jpeg,image/webp" multiple disabled={busy} onChange={(e) => void upload(e.target.files)} />
      </label>
      {error && (
        <p className={styles.problem} role="alert">
          {error}
        </p>
      )}
    </fieldset>
  )
}
