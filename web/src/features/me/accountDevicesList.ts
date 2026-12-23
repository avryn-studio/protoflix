import { Laptop, Monitor, Smartphone, Tablet, Tv } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { ago } from '../../lib/accounts'
import type { ServerDevice } from '../../lib/accounts'
import { t } from '../../i18n'

export type Device = { id: string; name: string; detail: string; icon: LucideIcon; current?: boolean }
export type DemoId = keyof typeof t.account.devices.demo
const demoIcons: Record<DemoId, LucideIcon> = { d1: Laptop, d2: Tv, d3: Tablet, d4: Monitor }
export const demoDevices = Object.keys(demoIcons) as DemoId[]

/** A demo device, in the language shown. */
export function fromDemo(id: DemoId): Device {
  return { id, ...t.account.devices.demo[id], icon: demoIcons[id], current: id === 'd1' }
}

/** A server device, said the way the screen shows devices: its kind in words, not the client's id. */
export function fromServer(d: ServerDevice): Device {
  const td = t.account.devices
  const client = d.client.toLowerCase()
  const tv = client.includes('tv')
  const mobile = !tv && (client.includes('android') || client.includes('ios') || client.includes('mobile'))
  const web = !tv && !mobile && client.includes('web')
  const icon = tv ? Tv : mobile ? Smartphone : web ? Laptop : Monitor
  const kind = tv ? td.kinds.tv : mobile ? td.kinds.mobile : web ? td.kinds.web : d.client
  const where = d.network === 'remote' ? td.remote : td.home
  return { id: d.id, name: d.current ? td.thisBrowser : d.name, detail: `${d.current ? d.name : kind} · ${where} · ${d.current ? td.activeNow : ago(d.last_seen_at)}`, icon, current: d.current }
}
