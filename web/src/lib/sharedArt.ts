/*
 * The card clicked becomes the title page's picture (View Transitions):
 * the card's image and the title's hero share one name for the length of
 * the page change, and the browser moves one into the other. Nothing is
 * named without support, or when the person asks for less motion.
 */

const NAME = 'title-art'
/** The hero's words: named too, so they stay above the growing picture. */
const COPY = 'title-copy'
let pending: string | null = null
let timer = 0

function clear() {
  // The card and the hero alike: once the page has changed, nothing keeps the name.
  for (const el of document.querySelectorAll<HTMLElement>('[data-shared-art], [data-title-hero] > *')) {
    if (el.style.viewTransitionName === NAME || el.style.viewTransitionName === COPY) el.style.viewTransitionName = ''
  }
  pending = null
}

const able = () => 'startViewTransition' in document && !window.matchMedia('(prefers-reduced-motion: reduce)').matches // i18n-ignore: media query

/** On a card's click: names its picture (the `[data-shared-art]` inside it) for the coming page change. */
export function markCardArt(card: HTMLElement, id: string) {
  const art = card.querySelector<HTMLElement>('[data-shared-art]')
  if (!art || !able()) return
  clear()
  art.style.viewTransitionName = NAME
  pending = id
  // Long enough for the change to take place; a card left on screen must not keep the name.
  window.clearTimeout(timer)
  timer = window.setTimeout(clear, 1200)
}

/** The title page's hero: its style, named when it was reached from that title's card. */
export const heroArtStyle = (id: string) => (pending === id ? { viewTransitionName: NAME } : undefined)

/** The hero's words, on the same page change. */
export const heroCopyStyle = (id: string) => (pending === id ? { viewTransitionName: COPY } : undefined)
