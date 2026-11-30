import { setLocale, type Locale } from '../i18n'
import { api } from './api'
import { refreshServerSession } from './serverSession'

/*
 * The interface language as a setting (frontend.md §3.8): each account's own
 * (PATCH /me {locale}), and the server's default one, for new accounts and
 * the login screen (PUT /admin/server/default-locale, admins only).
 */

/** The account's language: shown at once, kept on the account, then read back. */
export async function saveAccountLocale(locale: Locale) {
  await api('/api/v1/me', { method: 'PATCH', body: { locale } })
  await setLocale(locale)
  await refreshServerSession()
}

/** The server's default language. Existing accounts keep theirs. */
/** The server's name (revue V1 1.11): the one devices and linked servers see. */
export const saveServerName = (name: string) => api<{ name: string }>('/api/v1/admin/server/name', { method: 'PUT', body: { name } })

export const saveServerLocale = (locale: Locale) =>
  api<{ default_locale: string }>('/api/v1/admin/server/default-locale', { method: 'PUT', body: { default_locale: locale } })
