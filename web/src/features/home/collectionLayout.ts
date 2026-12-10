/*
 * On a wide screen the wall has four columns; the lead takes two of them on
 * two rows. So that the wall ends on a full row rather than on a lone tile,
 * the last ones widen: one alone becomes a banner across the four columns,
 * two share them, three give the first of them two columns.
 */
export function spanOf(i: number, n: number): 'wide' | 'full' | undefined {
  if (n < 4 || i === 0) return undefined
  const j = i - 1
  const others = n - 1
  if (others <= 4) return others === 3 && j === 2 ? 'wide' : undefined
  const tail = others - 4
  const r = tail % 4
  const lastRow = 4 + tail - r
  if (r === 1 && j === lastRow) return 'full'
  if (r === 2 && j >= lastRow) return 'wide'
  if (r === 3 && j === lastRow) return 'wide'
  return undefined
}
