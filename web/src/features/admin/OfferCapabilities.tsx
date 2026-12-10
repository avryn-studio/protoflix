import { AlertTriangle, Check, Clock, Database, Globe, PanelsTopLeft, Search as SearchIcon } from 'lucide-react'
import type { ModuleOffer } from '../../lib/moduleStore'
import { t } from '../../i18n'
import parts from './ModuleParts.module.css'
import { hostLabel, receivedLabel } from './offerWords'

type Caps = Pick<ModuleOffer, 'network' | 'roles' | 'storage' | 'timer_min' | 'surfaces'>

/**
 * What a module will be able to do, as the administrator agrees to it: the
 * same list wherever a module is installed (the catalogue, a file, the editor).
 * The reasons are the author's words: for a module the project did not publish,
 * they are quoted as such. Where it shows, and to whom, is part of it: a form
 * shown to every account can ask anything of them (audit V1, 5.2).
 */
export function OfferCapabilities({ caps, official }: { caps: Caps; official: boolean }) {
  const ts = t.server.modules.store
  const tc = t.server.modules.catalog
  const ta = t.server.modules.apps
  const why = (w: string) => (official ? w : ts.authorSays(w))
  return (
    <ul className={parts.caps}>
      {caps.network.length === 0 && (
        <li>
          <span className={parts.capIcon} aria-hidden="true">
            <Check size={15} />
          </span>
          <span>
            <b>{ts.noNetwork}</b>
          </span>
        </li>
      )}
      {caps.network.map((u) => (
        <li key={u.host ?? 'raw'}>
          <span className={parts.capIcon} data-raw={u.raw || undefined} aria-hidden="true">
            {u.raw ? <AlertTriangle size={15} /> : <Globe size={15} />}
          </span>
          <span>
            <b>{u.raw ? tc.rawNetwork : tc.contacts(hostLabel(u.host ?? ''))}</b>
            {u.why && <small>{why(u.why)}</small>}
            {!!u.receives?.length && <small className={parts.receives}>{ts.receives(u.receives.map(receivedLabel).join(', '))}</small>}
          </span>
        </li>
      ))}
      {(caps.roles ?? []).map((role) => (
        <li key={role}>
          <span className={parts.capIcon} aria-hidden="true">
            <SearchIcon size={15} />
          </span>
          <span>
            <b>{ts.roleLabel(role)}</b>
          </span>
        </li>
      ))}
      {(caps.surfaces ?? []).map((s) => (
        <li key={s.name}>
          <span className={parts.capIcon} aria-hidden="true">
            <PanelsTopLeft size={15} />
          </span>
          <span>
            <b>{ta.placements[s.placement] ?? s.placement}</b>
            <small>{ts.seenBy(ta.audiences[s.audience] ?? s.audience)}</small>
          </span>
        </li>
      ))}
      {caps.storage && (
        <li>
          <span className={parts.capIcon} aria-hidden="true">
            <Database size={15} />
          </span>
          <span>
            <b>{ts.storage}</b>
          </span>
        </li>
      )}
      {!!caps.timer_min && (
        <li>
          <span className={parts.capIcon} aria-hidden="true">
            <Clock size={15} />
          </span>
          <span>
            <b>{ts.timer(ts.everyMinutes(caps.timer_min))}</b>
          </span>
        </li>
      )}
    </ul>
  )
}
