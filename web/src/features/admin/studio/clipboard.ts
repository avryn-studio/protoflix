import type { GraphNode } from './model'

/* What was copied, kept while the editor is open: it may go into another draft. */

let copied: GraphNode | null = null

export const copyCard = (n: GraphNode) => {
  copied = { ...n }
}

export const copiedCard = () => copied
