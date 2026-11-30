import type { Manifest, Surface } from '../api'

/** A new screen, free in the manifest, shown on the site in the menu. */
export function newSurface(manifest: Manifest): Surface {
  const taken = new Set((manifest.surfaces ?? []).map((s) => s.name))
  let name = 'page'
  for (let i = 2; taken.has(name); i++) name = `page_${i}`
  // The name a new screen starts with, in both languages the manifest holds.
  // i18n-ignore: content of the manifest, in its two languages
  const label = { fr: 'Nouvel écran', en: 'New screen' }
  return { name, placement: 'nav', clients: { web: true, tv: false }, audience: 'everyone', refresh_s: 0, label: { fr: label.fr, en: label.en }, icon: 'sparkles' }
}

