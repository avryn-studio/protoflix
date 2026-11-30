import { RotateCcw } from 'lucide-react'
import { createElement, useState } from 'react'
import { errorText } from '../../api/errors'
import { invalidate, useResourceIf } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { Select } from '../../design/primitives/Field'
import { Switch } from '../../design/primitives/Switch'
import { toast } from '../../design/primitives/toast'
import { useOnServer } from '../../lib/library'
import { t } from '../../i18n'
import { surfaceIcon } from './icons'
import { adminSurfacesResource, setSurface, surfaceListResource } from './surfaces'
import type { AdminSurface, AdminSurfaceClient, Client } from './types'
import styles from './Surfaces.module.css'

/*
 * « Dans les applications », in a module's detail (ADR 0030): each surface
 * the module declares, and for each client (the site, the TV) whether it
 * shows and to whom. The module proposes; the administrator decides, and
 * can go back to what the module proposes. Nothing on a server without
 * surfaces, or for a module without any.
 */

const CLIENTS: Client[] = ['web', 'tv', 'mobile']

export function SurfaceSettings({ module }: { module: string }) {
  const onServer = useOnServer()
  const snap = useResourceIf(onServer, adminSurfacesResource, module)
  const ta = t.server.modules.apps
  const list = snap.data ?? []
  if (!list.length) return null
  return (
    <section className={styles.apps} aria-labelledby={`apps-${module}`}>
      <h3 id={`apps-${module}`}>{ta.title}</h3>
      <p className={styles.appsLead}>{ta.lead}</p>
      {!list[0].module_enabled && <p className={styles.appsOff}>{ta.moduleOff}</p>}
      <ul className={styles.appsList}>
        {list.map((s) => (
          <SurfaceRow key={s.name} s={s} />
        ))}
      </ul>
    </section>
  )
}

function SurfaceRow({ s }: { s: AdminSurface }) {
  const ta = t.server.modules.apps
  return (
    <li className={styles.appsItem}>
      <header>
        <span className={styles.appsIcon} aria-hidden="true">
          {createElement(surfaceIcon(s.icon, s.icon_paths), { size: 16 })}
        </span>
        <span>
          <b>{s.label}</b>
          <small>{ta.placements[s.placement] ?? s.placement}</small>
        </span>
      </header>
      <div className={styles.appsClients}>
        {CLIENTS.filter((c) => s.clients[c]).map((c) => (
          <ClientRow key={c} s={s} client={c} v={s.clients[c]!} />
        ))}
      </div>
    </li>
  )
}

function ClientRow({ s, client, v }: { s: AdminSurface; client: Client; v: AdminSurfaceClient }) {
  const ta = t.server.modules.apps
  const [busy, setBusy] = useState(false)
  const audiences = s.audiences?.length ? s.audiences : [v.audience]
  const changed = v.enabled !== v.default.enabled || v.audience !== v.default.audience
  const name = ta.clients[client]
  const save = (body: { enabled?: boolean | null; audience?: string | null }) => {
    setBusy(true)
    setSurface(s.module, s.name, { client, ...body })
      .then(() => {
        invalidate(adminSurfacesResource)
        invalidate(surfaceListResource)
      })
      .catch((e) => toast(errorText(e, 'modules')))
      .finally(() => setBusy(false))
  }
  return (
    <div className={styles.appsClient} data-off={!v.enabled || undefined}>
      <span className={styles.appsClientName}>{name}</span>
      <Switch label={v.enabled ? ta.hide(s.label, name) : ta.show(s.label, name)} checked={v.enabled} disabled={busy} onChange={(on) => save({ enabled: on })} />
      <Select aria-label={ta.audienceOf(s.label, name)} value={v.audience} disabled={busy || !v.enabled} onChange={(e) => save({ audience: e.target.value })}>
        {audiences.map((a) => (
          <option key={a} value={a}>
            {ta.audiences[a] ?? a}
          </option>
        ))}
      </Select>
      <span className={styles.appsDefault}>
        {changed ? (
          <Button variant="ghost" size="sm" icon={<RotateCcw size={14} />} disabled={busy} onClick={() => save({ enabled: null, audience: null })}>
            {ta.reset}
          </Button>
        ) : (
          ta.asProposed
        )}
      </span>
    </div>
  )
}
