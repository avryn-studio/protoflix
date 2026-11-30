// @vitest-environment jsdom
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { cardFrame, onCardKeys, pointerOnly } from './cardKeys'

function Row() {
  return (
    <ul>
      {['a', 'b', 'c'].map((id) => (
        <li key={id}>
          <a href={`#${id}`} {...cardFrame} onKeyDown={onCardKeys}>
            {id}
          </a>
          <button {...pointerOnly}>play {id}</button>
        </li>
      ))}
    </ul>
  )
}

afterEach(cleanup)

describe('cards by keyboard', () => {
  it('are one tab stop each: their shortcuts are out of the tab order', () => {
    const { getAllByRole } = render(<Row />)
    expect(getAllByRole('button').every((b) => b.tabIndex === -1)).toBe(true)
  })

  it('move with the arrows, and stop at the ends', () => {
    const { getByText } = render(<Row />)
    getByText('a').focus()
    fireEvent.keyDown(getByText('a'), { key: 'ArrowRight' })
    expect(document.activeElement?.textContent).toBe('b')
    fireEvent.keyDown(getByText('b'), { key: 'ArrowLeft' })
    fireEvent.keyDown(getByText('a'), { key: 'ArrowLeft' })
    expect(document.activeElement?.textContent).toBe('a')
  })
})
