import { useLayoutEffect } from 'react'

/**
 * Gives the whole shell (rail, search, buttons) the colour of the title on
 * screen: --ambient on the root plus the data-ambient switch (index.css).
 * Set and removed in layout effects so that, on navigation, the page that
 * leaves clears it before the page that arrives sets its own.
 */
export function useAmbient(color: string | undefined) {
  useLayoutEffect(() => {
    if (!color) return
    const root = document.documentElement
    root.style.setProperty('--ambient', color)
    root.dataset.ambient = ''
    return () => {
      root.style.removeProperty('--ambient')
      delete root.dataset.ambient
    }
  }, [color])
}
