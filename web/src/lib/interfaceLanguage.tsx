import { Fragment, useEffect, useState, type ReactNode } from 'react'
import { resetStore } from '../api/store'
import { onLocale, resolveLocale, setLocale, useLocale } from '../i18n'
import { usePrefs } from './account'
import { authApi, useServerSession } from './serverSession'

/*
 * Which language the interface shows (frontend.md §3.8): the signed-in
 * account's (me.locale), else the server's default language (the login
 * screen), else this browser's. The demo keeps its choice in the browser.
 */
function useResolvedLocale() {
  const session = useServerSession()
  const demo = usePrefs().language
  const [serverDefault, setServerDefault] = useState<string | null>(null)
  const signedOut = session.state === 'signed_out'

  useEffect(() => {
    if (!signedOut || serverDefault) return
    let live = true
    authApi
      .info()
      .then((i) => live && setServerDefault(i.default_locale ?? null))
      .catch(() => undefined)
    return () => {
      live = false
    }
  }, [signedOut, serverDefault])

  useEffect(() => {
    if (session.state === 'checking') return
    const next =
      session.state === 'signed_in' ? resolveLocale(session.me.locale, serverDefault) : session.state === 'absent' ? resolveLocale(demo) : serverDefault ? resolveLocale(null, serverDefault) : null
    if (next) void setLocale(next)
  }, [session, serverDefault, demo])
}

// What was read in the former language (names, labels built from data) is read again.
onLocale(() => resetStore())

/**
 * The app, drawn again from the top when the language changes: no text of
 * the former language survives, and what was read in it is read again.
 */
export function InterfaceLanguage({ children }: { children: ReactNode }) {
  useResolvedLocale()
  const locale = useLocale()
  return <Fragment key={locale}>{children}</Fragment>
}
