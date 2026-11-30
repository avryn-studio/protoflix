import { createContext, useContext } from 'react'

/**
 * Shared state between the brand mark (top bar) and the side rail: in the
 * management console, the mark unfolds the rail into a labelled panel.
 */
export type RailState = {
  expanded: boolean
  setExpanded: (v: boolean | ((prev: boolean) => boolean)) => void
}

export const RailContext = createContext<RailState>({ expanded: false, setExpanded: () => {} })

export const useRail = () => useContext(RailContext)
