// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Dialog } from './Dialog'
import { Field, TextInput } from './Field'
import { Segmented } from './Segmented'
import { Switch } from './Switch'
import { dismissToast, toast } from './toast'
import { Toaster } from './Toaster'

afterEach(cleanup)

// jsdom has no layout: the sliding pill only needs the observer to exist.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

const key = (k: string, shift = false) => fireEvent.keyDown(document.activeElement ?? document.body, { key: k, shiftKey: shift })

describe('Dialog', () => {
  function Host({ onClose = () => {} }: { onClose?: () => void }) {
    const [open, setOpen] = useState(false)
    return (
      <>
        <button onClick={() => setOpen(true)}>Ouvrir</button>
        {open && (
          <Dialog
            label="Réglages"
            onClose={() => {
              onClose()
              setOpen(false)
            }}
          >
            <button>Premier</button>
            <input aria-label="Nom" data-autofocus />
            <button>Dernier</button>
          </Dialog>
        )}
      </>
    )
  }

  it('moves focus in, traps Tab, and gives it back on close', () => {
    render(<Host />)
    const opener = screen.getByText('Ouvrir')
    opener.focus()
    fireEvent.click(opener)
    expect(screen.getByRole('dialog', { name: 'Réglages' })).toBeTruthy()
    expect(document.activeElement).toBe(screen.getByLabelText('Nom'))

    screen.getByText('Dernier').focus()
    key('Tab')
    expect(document.activeElement).toBe(screen.getByText('Premier'))
    key('Tab', true)
    expect(document.activeElement).toBe(screen.getByText('Dernier'))

    key('Escape')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(document.activeElement).toBe(opener)
  })

  it('closes only the topmost dialog on Escape', () => {
    const outer = vi.fn()
    const inner = vi.fn()
    render(
      <Dialog label="Dessous" onClose={outer}>
        <button>a</button>
        <Dialog label="Dessus" onClose={inner}>
          <button>b</button>
        </Dialog>
      </Dialog>,
    )
    expect(document.activeElement?.textContent).toBe('b')
    key('Escape')
    expect(inner).toHaveBeenCalledTimes(1)
    expect(outer).not.toHaveBeenCalled()
  })

  it('makes the page behind inert while open', () => {
    const root = document.createElement('div')
    root.id = 'root'
    document.body.appendChild(root)
    const { unmount } = render(
      <Dialog label="x" onClose={() => {}}>
        <button>ok</button>
      </Dialog>,
    )
    expect(root.inert).toBe(true)
    unmount()
    expect(root.inert).toBe(false)
    root.remove()
  })
})

describe('Segmented', () => {
  function Host() {
    const [v, setV] = useState<'a' | 'b' | 'c'>('a')
    return (
      <Segmented
        label="Vue"
        value={v}
        onChange={setV}
        options={[
          { id: 'a', label: 'Un' },
          { id: 'b', label: 'Deux' },
          { id: 'c', label: 'Trois' },
        ]}
      />
    )
  }

  it('is one tab stop, and the arrows move and choose', () => {
    render(<Host />)
    const radios = screen.getAllByRole('radio')
    expect(radios.map((r) => r.tabIndex)).toEqual([0, -1, -1])
    radios[0].focus()
    key('ArrowRight')
    expect(screen.getByRole('radio', { name: 'Deux' }).getAttribute('aria-checked')).toBe('true')
    expect(document.activeElement).toBe(screen.getByRole('radio', { name: 'Deux' }))
    key('End')
    expect(screen.getByRole('radio', { name: 'Trois' }).getAttribute('aria-checked')).toBe('true')
    key('ArrowRight')
    expect(screen.getByRole('radio', { name: 'Un' }).getAttribute('aria-checked')).toBe('true')
    key('ArrowLeft')
    expect(document.activeElement).toBe(screen.getByRole('radio', { name: 'Trois' }))
  })
})

describe('Switch', () => {
  it('is a named switch that reports its new state', () => {
    const onChange = vi.fn()
    render(<Switch checked={false} onChange={onChange} label="Activer" />)
    const sw = screen.getByRole('switch', { name: 'Activer' })
    fireEvent.click(sw)
    expect(onChange).toHaveBeenCalledWith(true)
  })
})

describe('Field', () => {
  it('ties the label, the help and the error to the control', () => {
    render(
      <Field label="Nom" hint="Visible par tous" error="Trop court">
        <TextInput />
      </Field>,
    )
    const input = screen.getByLabelText('Nom')
    const described = (input.getAttribute('aria-describedby') ?? '').split(' ').map((id) => document.getElementById(id)?.textContent)
    expect(described).toEqual(['Visible par tous', 'Trop court'])
    expect(input.getAttribute('aria-invalid')).toBe('true')
  })
})

describe('toast', () => {
  it('shows one notice, runs its action, and goes away by itself', () => {
    vi.useFakeTimers()
    const undo = vi.fn()
    render(<Toaster />)
    act(() => toast('Retiré de votre liste', { action: { label: 'Annuler', run: undo } }))
    fireEvent.click(screen.getByText('Annuler'))
    expect(undo).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Retiré de votre liste')).toBeNull()

    act(() => toast('Enregistré'))
    expect(screen.getByText('Enregistré')).toBeTruthy()
    act(() => vi.advanceTimersByTime(4000))
    expect(screen.queryByText('Enregistré')).toBeNull()
    act(() => dismissToast())
    vi.useRealTimers()
  })
})
