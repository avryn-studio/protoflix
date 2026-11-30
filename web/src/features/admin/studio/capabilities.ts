import type { Check, Manifest } from './api'

type Caps = NonNullable<Manifest['capabilities']>

/**
 * The capabilities the graph needs, keeping the reasons already written: the
 * hosts, the address set, what each receives (a secret, someone's viewing), kept
 * data and the shortest timer. The server checks the same, and shows it all to
 * the administrator before installing.
 */
export function withCapabilities(m: Manifest, check: Check | null): Manifest {
  const a = check?.analysis
  if (!a) return m
  const old = m.capabilities ?? {}
  const received = (host: string) => {
    const out = Object.entries(a.secret_hosts ?? {})
      .filter(([, hosts]) => hosts.includes(host))
      .map(([key]) => `secret:${key}`) // i18n-ignore
    if (a.viewing?.includes(host)) out.unshift('viewing') // i18n-ignore
    if (a.account?.includes(host)) out.unshift('account') // i18n-ignore
    return out.sort()
  }
  const caps: Caps = {}
  const hosts = (a.hosts ?? []).map((host) => {
    const r = received(host)
    return { host, why: old.network_hosts?.find((h) => h.host === host)?.why ?? '', ...(r.length ? { receives: r } : {}) }
  })
  if (hosts.length) caps.network_hosts = hosts
  if (a.configured_setting) {
    const r = received(`setting:${a.configured_setting}`) // i18n-ignore
    caps.network_configured = { setting: a.configured_setting, why: old.network_configured?.why ?? '', ...(r.length ? { receives: r } : {}) }
  }
  // Any public address (« Requête vers une adresse publique »).
  if (a.public) {
    const r = received('public') // i18n-ignore
    caps.network_public = { why: old.network_public?.why ?? '', ...(r.length ? { receives: r } : {}) }
  }
  if (a.storage) caps.storage = true
  if (a.timer_min) caps.timer_min = a.timer_min
  // The roles the graph takes, and the category they make (the server checks both).
  const roles = a.roles ?? []
  // i18n-ignore: roles and a category
  const category = roles.some((r) => ['search', 'transfer', 'debrid', 'downloads'].includes(r)) ? 'acquisition' : roles.some((r) => ['subtitles', 'metadata'].includes(r)) ? 'metadata' : roles.includes('music') ? 'music' : roles.includes('tv') || roles.includes('recordings') ? 'live_tv' : m.category
  const sameRoles = JSON.stringify(roles) === JSON.stringify(m.roles ?? [])
  if (JSON.stringify(caps) === JSON.stringify(old) && sameRoles && category === m.category) return m
  const out: Manifest = { ...m, capabilities: caps, category }
  if (roles.length) out.roles = roles
  else delete out.roles
  return out
}
