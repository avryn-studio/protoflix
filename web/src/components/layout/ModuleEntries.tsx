import { menuIcon, menuLabel } from '../../features/surfaces/origin'
import { surfacePath, useSurfaces } from '../../features/surfaces/surfaceList'
import { NavItem } from './SideNav'
import type { Item } from './SideNav'

/**
 * The menu entries of module pages (ADR 0030), after the site's own. A page
 * the site draws itself (Downloads) is off on the web by the server's
 * default, so it does not come twice. An entry may not take the name of one
 * of the site's own (« Compte »), nor its marks (a phone's bar shows icons
 * only): it then shows the module's name, and the neutral mark.
 */
export function ModuleEntries({ from }: { from: number }) {
  const pages = useSurfaces('nav').map((s): Item => ({ to: surfacePath(s.module, s.name), label: menuLabel(s), icon: menuIcon(s) }))
  return (
    <>
      {pages.map((item, i) => (
        <NavItem key={item.to} item={item} order={from + i} />
      ))}
    </>
  )
}
