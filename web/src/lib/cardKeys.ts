import type { KeyboardEvent } from 'react'

/*
 * Keyboard in rows and grids of cards (posters, the 4K shelf): each card is
 * one tab stop, its link; the arrows move between cards. The card's own
 * shortcuts (quality, genre, year, play, my list) are for the pointer; the
 * title page offers them all to the keyboard.
 */

/** Marks a card's link, the one stop of the card. */
export const cardFrame = { 'data-card-frame': '' } as const

/** Left and right (and up and down) move to the previous or next card around this one. */
export function onCardKeys(e: KeyboardEvent<HTMLElement>) {
  const step = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0
  if (!step) return
  // The nearest ancestor holding several cards: the row or the grid this card is in.
  let scope: HTMLElement | null = e.currentTarget.parentElement
  while (scope && scope.querySelectorAll('[data-card-frame]').length < 2) scope = scope.parentElement
  if (!scope) return
  const frames = [...scope.querySelectorAll<HTMLElement>('[data-card-frame]')]
  const next = frames[frames.indexOf(e.currentTarget) + step]
  if (!next) return
  e.preventDefault()
  next.focus()
  next.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}

/** For a card's pointer-only shortcuts: out of the tab order, still clickable. */
export const pointerOnly = { tabIndex: -1 } as const
