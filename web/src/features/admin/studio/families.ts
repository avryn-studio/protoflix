import { useEffect, useState } from 'react'
import type { ComponentType } from 'react'
import { Braces, Database, GitBranch, Globe, LayoutPanelTop, ScrollText, SlidersHorizontal, SquareFunction, Zap } from 'lucide-react'
import type { LucideProps } from 'lucide-react'
import type { CardDoc } from '../../../i18n/fr/cardDocs'
import type { Card } from './model'

/* The families of cards, in the palette's order, with their icon and colour. */

export const FAMILIES = ['event', 'flow', 'data', 'network', 'storage', 'settings', 'interface', 'log', 'function'] as const

export const familyIcon: Record<string, ComponentType<LucideProps>> = {
  event: Zap,
  flow: GitBranch,
  data: Braces,
  network: Globe,
  storage: Database,
  settings: SlidersHorizontal,
  interface: LayoutPanelTop,
  log: ScrollText,
  function: SquareFunction,
}

/** A card's family, or « log » (grey) for one this editor does not know. */
export const familyOf = (card: Card | undefined): string => (card && card.family in familyIcon ? card.family : 'log')

export const hueOf = (family: string) => `var(--hue-card-${family})`

export type { CardDoc }

const loaded: Record<string, Record<string, CardDoc>> = {}

/** The sheets of the cards, fetched with the editor only, in the person's language. */
export function useCardDocs(locale: string): Record<string, CardDoc> | null {
  const lang = locale.startsWith('fr') ? 'fr' : 'en'
  // Bumped when a language's sheets arrive, to draw again.
  const [, setRound] = useState(0)
  useEffect(() => {
    if (loaded[lang]) return
    let live = true
    const load = lang === 'fr' ? import('../../../i18n/fr/cardDocs') : import('../../../i18n/en/cardDocs')
    load
      .then((m) => {
        loaded[lang] = m.cardDocs
        if (live) setRound((r) => r + 1)
      })
      .catch(() => {})
    return () => {
      live = false
    }
  }, [lang])
  return loaded[lang] ?? null
}
