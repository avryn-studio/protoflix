import type { Content } from './data'
import type { ViewProps } from './view'

export function PdfView(_: ViewProps & { onOpened: (o: { toc: Content['toc']; pages: number }) => void }) {
  return null
}
