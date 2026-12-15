import { t } from '../i18n'
import type { Module } from './catalog'

/*
 * A server module said in the interface's language: its name, description
 * and settings come from the dictionary by module id and setting key (both
 * stable); anything not found there keeps the server's own text.
 */
/** Why modules are not confined, in the language shown when the server's reason (English) is a known one. */
export const confinementReason = (reason?: string | null) => (reason && /landlock/i.test(reason) ? t.server.modules.notices.noLandlock : (reason ?? ''))

/** A notice in the interface's language. An unknown code is shown, never dropped: it may warn of a risk. */
export function noticeText(n: { code: string; detail?: string }): string {
  const say = t.server.modules.notices
  if (n.code === 'no_confinement') return say.noConfinement(confinementReason(n.detail))
  if (n.code === 'no_limits') return say.noLimits
  if (n.code === 'development') return say.development
  if (n.code === 'unofficial') return say.unofficial(n.detail ?? '')
  return n.detail ? `${n.code} : ${n.detail}` : n.code
}

/** A module, or a function of the server with a module's shape (ServerFeature). */
export function translateModule<M extends Pick<Module, 'id' | 'name' | 'description' | 'settings'> & Partial<Pick<Module, 'capabilities' | 'state_detail'>>>(m: M): M {
  const tx = t.server.moduleTexts[m.id]
  if (!tx) return m
  const caps = m.capabilities
  return {
    ...m,
    name: tx.name,
    description: tx.description,
    ...(m.state_detail && tx.details?.[m.state_detail] ? { state_detail: tx.details[m.state_detail] } : {}),
    settings: m.settings.map((s) => {
      const f = tx.settings[s.key]
      if (!f) return s
      const choices = f.choices && s.choices?.map((c) => ({ ...c, label: f.choices?.[c.value] ?? c.label }))
      return { ...s, label: f.label, help: f.help ?? s.help, ...(choices ? { choices } : {}) }
    }),
    ...(caps && {
      capabilities: {
        ...caps,
        network: caps.network?.map((n) => {
          const f = tx.network?.[n.host]
          return f ? { ...n, host: f.host ?? n.host, why: f.why } : n
        }),
        storage: tx.storage && caps.storage?.length === tx.storage.length ? tx.storage : caps.storage,
      },
    }),
  }
}
