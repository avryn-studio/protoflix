import { useEffect } from 'react'
import { useMatches } from 'react-router-dom'

/*
 * The tab's title follows the page (frontend.md §3.5): "Films · ProtoFlix".
 * Static pages declare it on their route (handle.title); pages whose title
 * comes from data (a film, the player) call usePageTitle themselves.
 */

const BRAND = 'ProtoFlix'

export const pageTitle = (title?: string | null) => (title ? `${title} · ${BRAND}` : BRAND)

/** Sets the tab's title while the page is shown (nothing while the title is unknown). */
export function usePageTitle(title: string | null | undefined) {
  useEffect(() => {
    if (title) document.title = pageTitle(title)
  }, [title])
}

/** A route's title: a function, so it is read in the language shown (`() => t.shell.nav.films`). */
type Handle = { title?: string | (() => string) }

/** The deepest route's declared title, applied to the tab (the shell calls it once). */
export function useRouteTitle() {
  const matches = useMatches()
  const deepest = matches[matches.length - 1]
  const declared = (deepest?.handle as Handle | undefined)?.title
  const title = typeof declared === 'function' ? declared() : declared
  useEffect(() => {
    // Routes without a declared title (a film's page) set their own.
    if (title) document.title = pageTitle(title)
  }, [title])
}
