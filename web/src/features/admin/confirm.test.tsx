// @vitest-environment jsdom
import { cleanup, fireEvent, render } from '@testing-library/react'
import { StrictMode, useState } from 'react'
import { afterEach, describe, expect, it } from 'vitest'
import { ConfirmActions } from './ui'

afterEach(cleanup)

function Asker() {
  const [open, setOpen] = useState(false)
  return (
    <StrictMode>
      <button id="ask" onClick={() => setOpen(true)}>
        Scan complet
      </button>
      {open && <ConfirmActions confirm="Lancer" onConfirm={() => setOpen(false)} onCancel={() => setOpen(false)} back={() => document.getElementById('ask')} />}
    </StrictMode>
  )
}

describe('a question asked in place', () => {
  it('starts on « Annuler », never on the action', () => {
    const { getByText } = render(<Asker />)
    fireEvent.click(getByText('Scan complet'))
    expect(document.activeElement?.textContent).toBe('Annuler')
  })

  it('closes with Escape and gives focus back to what asked', () => {
    const { getByText, queryByText } = render(<Asker />)
    fireEvent.click(getByText('Scan complet'))
    fireEvent.keyDown(document.activeElement!, { key: 'Escape' })
    expect(queryByText('Lancer')).toBeNull()
    expect(document.activeElement?.id).toBe('ask')
  })
})
