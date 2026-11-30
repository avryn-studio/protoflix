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
  if (n.code === 'development') return say.development
  if (n.code === 'unofficial') return say.unofficial(n.detail ?? '')
  return n.detail ? `${n.code} : ${n.detail}` : n.code
}

/** A module, or a function of the server with a module's shape (ServerFeature). */
export function translateModule<M extends Pick<Module, 'id' | 'name' | 'description' | 'settings'>>(m: M): M {
  const tx = t.server.moduleTexts[m.id]
  if (!tx) return m
  return {
    ...m,
    name: tx.name,
    description: tx.description,
    settings: m.settings.map((s) => {
      const f = tx.settings[s.key]
      return f ? { ...s, label: f.label, help: f.help ?? s.help } : s
    }),
  }
}
