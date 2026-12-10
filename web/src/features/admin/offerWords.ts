import { t } from '../../i18n'

/** A declared host in words: a name, or "*." and a domain for every name under it (ADR 0024). */
export function hostLabel(h: string): string {
  return h.startsWith('*.') ? t.server.modules.capabilities.subdomains(h.slice(2)) : h // i18n-ignore
}

/** What a host receives, in words: "viewing" or "secret:<key>". */
export function receivedLabel(r: string): string {
  const ts = t.server.modules.store
  if (r === 'viewing') return ts.viewing
  if (r === 'account') return ts.account // i18n-ignore
  return r.startsWith('secret:') ? ts.secret(r.slice(7)) : r
}

/** What an update adds (store.addedCapabilities), in words. */
export function addedLabel(a: string): string {
  const ts = t.server.modules.store
  if (a.startsWith('role:')) return ts.addedRole(a.slice(5)) // i18n-ignore
  const [what, received] = a.split(' ← ')
  // A new surface, or one moved or shown to more people (audit V1, 5.2): « surface:nom ← home/everyone ».
  if (what.startsWith('surface:')) {
    const name = what.slice(8)
    if (!received) return ts.addedSurface(name)
    const [placement, audience] = received.split('/')
    const ta = t.server.modules.apps
    return ts.addedSurfaceMoved(name, ta.placements[placement] ?? placement, ta.audiences[audience] ?? audience)
  }
  const host = what === 'network.configured' ? ts.configuredHost : what === 'network.public' ? ts.publicHost : hostLabel(what) // i18n-ignore
  if (received) return ts.addedSends(host, receivedLabel(received))
  switch (a) {
    case 'storage':
      return ts.addedStorage
    case 'timer':
      return ts.addedTimer
    case 'network.raw': // i18n-ignore
      return ts.addedRaw
    case 'network.configured': // i18n-ignore
      return ts.addedConfigured
    case 'network.public': // i18n-ignore
      return ts.addedPublic
  }
  return a
}
