import { useSyncExternalStore } from 'react'

/*
 * Whether the screen is a phone's: the width at which the side rail becomes
 * a tab bar (tokens.css). For layouts measured in script (VirtualGrid), whose
 * CSS changes at the same width.
 */
const QUERY = '(max-width: 700px)' // i18n-ignore: media query

const subscribe = (on: () => void) => {
  const mq = window.matchMedia(QUERY)
  mq.addEventListener('change', on)
  return () => mq.removeEventListener('change', on)
}

export const usePhone = () => useSyncExternalStore(subscribe, () => window.matchMedia(QUERY).matches, () => false)
