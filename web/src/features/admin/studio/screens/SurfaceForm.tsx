import { t } from '../../../../i18n'
import type { Surface } from '../api'
import styles from '../Studio.module.css'

/*
 * A screen of the module as the manifest declares it: where it shows, for whom,
 * on which clients, with which name and icon. Set beside the screen itself, in
 * the Screens mode.
 */

// i18n-ignore: identifiers of the manifest
const placements = ['nav', 'home', 'title', 'title.action', 'player']
// i18n-ignore: identifiers of the manifest
const audiences = ['everyone', 'admins', 'downloads_allowed', 'live_tv_allowed']
// i18n-ignore: icon names
const icons = ['alert-triangle', 'bell', 'book-open', 'calendar', 'check', 'clock', 'download', 'film', 'folder', 'heart', 'history', 'image', 'info', 'list', 'music', 'pause', 'play', 'plus', 'radio', 'refresh-cw', 'search', 'settings', 'sparkles', 'star', 'subtitles', 'trash-2', 'tv', 'upload', 'user', 'users', 'x', 'zap']

export function SurfaceForm({ surface: s, onChange, onRemove }: { surface: Surface; onChange: (s: Partial<Surface>) => void; onRemove: () => void }) {
  const ts = t.server.studio.module
  return (
    <fieldset className={styles.group}>
      <legend>{ts.surfaceTitle}</legend>
      <div className={styles.surfaceGrid}>
        <label className={styles.field}>
          <span>{ts.labelFr}</span>
          <input value={s.label.fr} onChange={(e) => onChange({ label: { ...s.label, fr: e.target.value } })} />
        </label>
        <label className={styles.field}>
          <span>{ts.labelEn}</span>
          <input value={s.label.en} onChange={(e) => onChange({ label: { ...s.label, en: e.target.value } })} />
        </label>
        <label className={styles.field}>
          <span>{ts.placement}</span>
          <select value={s.placement} onChange={(e) => onChange({ placement: e.target.value })}>
            {placements.map((x) => (
              <option key={x} value={x}>
                {ts.placements[x as keyof typeof ts.placements]}
              </option>
            ))}
          </select>
        </label>
        <label className={styles.field}>
          <span>{ts.audience}</span>
          <select value={s.audience} onChange={(e) => onChange({ audience: e.target.value })}>
            {audiences.map((x) => (
              <option key={x} value={x}>
                {ts.audiences[x as keyof typeof ts.audiences]}
              </option>
            ))}
          </select>
        </label>
        <label className={styles.field}>
          <span>{ts.icon}</span>
          <select value={s.icon} onChange={(e) => onChange({ icon: e.target.value })}>
            {icons.map((x) => (
              <option key={x}>{x}</option>
            ))}
          </select>
        </label>
        <label className={styles.field}>
          <span>{ts.refresh}</span>
          <input type="number" min={0} max={86400} value={s.refresh_s} onChange={(e) => onChange({ refresh_s: Number(e.target.value) })} />
        </label>
      </div>
      <div className={styles.surfaceClients}>
        {(['web', 'tv'] as const).map((c) => (
          <label key={c} className={styles.check}>
            <input type="checkbox" checked={!!s.clients[c]} onChange={(e) => onChange({ clients: { ...s.clients, [c]: e.target.checked } })} />
            <span>{ts.clients[c]}</span>
          </label>
        ))}
      </div>
      <p className={styles.help}>
        {ts.surfaceName} : <code>{s.name}</code>
      </p>
      <button type="button" className={styles.linkButton} onClick={onRemove}>
        {ts.removeSurface}
      </button>
    </fieldset>
  )
}
