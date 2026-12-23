// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const phone = { on: false }
vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('max-width: 700px') && phone.on, addEventListener: () => {}, removeEventListener: () => {} }))
vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
)

const { AccountPage } = await import('./AccountPage')
const { t } = await import('../../i18n')
const { prefs } = await import('../../lib/account')
const tp = t.account.page

// No server answers here: the page runs on the demo account, as `vite dev` alone does.
const open = (hash = '') => {
  const router = createMemoryRouter([{ path: '/compte', element: <AccountPage /> }], { initialEntries: [`/compte${hash}`] })
  render(<RouterProvider router={router} />)
  return router
}
const section = () => document.querySelector<HTMLElement>('section[data-active]')

beforeEach(() => {
  phone.on = false
  window.scrollTo = () => {}
  window.scrollBy = () => {}
  Element.prototype.scrollIntoView = () => {}
})
afterEach(cleanup)

describe('« Mon compte »', () => {
  it('opens on playback, and says how each section stands before it is opened', () => {
    open()
    expect(section()?.id).toBe('lecture')
    const list = within(screen.getByRole('navigation', { name: tp.contents }))
    expect(list.getByRole('link', { name: new RegExp(tp.parts.devices) }).textContent).toContain(tp.connected(4))
    expect(list.getByRole('link', { name: new RegExp(tp.parts.playback) }).getAttribute('aria-current')).toBe('true')
    // The archive is the server's: absent without one.
    expect(list.queryByRole('link', { name: new RegExp(tp.parts.data) })).toBeNull()
  })

  it.each([
    ['#connexion', 'connexion'],
    ['#telephone', 'appareils'],
    ['#donnees', 'lecture'],
    ['#inconnu', 'lecture'],
  ])('%s leads to %s', (hash, id) => {
    open(hash)
    expect(section()?.id).toBe(id)
  })

  it('keeps what was being typed when another section is looked at', () => {
    open('#connexion')
    fireEvent.click(screen.getByRole('button', { name: t.common.edit }))
    fireEvent.change(screen.getByLabelText(t.account.quickCode.newCode), { target: { value: '12a34' } })
    fireEvent.click(screen.getByRole('link', { name: new RegExp(tp.parts.devices) }))
    expect(section()?.id).toBe('appareils')
    fireEvent.click(screen.getByRole('link', { name: new RegExp(tp.parts.signIn) }))
    expect((screen.getByLabelText(t.account.quickCode.newCode) as HTMLInputElement).value).toBe('1234')
  })

  it('on a phone, is a list; a section opens over it and gives the focus back on return', async () => {
    phone.on = true
    const router = open()
    expect(section()).toBeNull()
    fireEvent.click(screen.getByRole('link', { name: new RegExp(tp.parts.subtitles) }))
    expect(section()?.id).toBe('sous-titres')
    expect(document.activeElement?.id).toBe('sous-titres-title')
    fireEvent.click(within(section()!).getByRole('button', { name: tp.title }))
    await waitFor(() => expect(section()).toBeNull())
    expect((document.activeElement as HTMLElement).dataset.id).toBe('sous-titres')
    expect(router.state.location.hash).toBe('')
  })

  it('on a phone, a section reached by its link also leads back to the list', async () => {
    phone.on = true
    open('#connexion')
    fireEvent.click(within(section()!).getByRole('button', { name: tp.title }))
    await waitFor(() => expect(section()).toBeNull())
  })

  it('changes the name where it is read: Enter keeps it, Escape and an empty name do not', () => {
    open()
    const name = screen.getByLabelText(tp.displayName) as HTMLInputElement
    const was = name.value
    const type = (value: string, key: string) => {
      act(() => name.focus())
      fireEvent.change(name, { target: { value } })
      fireEvent.keyDown(name, { key })
    }
    type('Perdu', 'Escape')
    expect(name.value).toBe(was)
    type('   ', 'Enter')
    expect(name.value).toBe(was)
    type('Camille B.', 'Enter')
    expect(name.value).toBe('Camille B.')
    expect(screen.getByText(tp.saved)).toBeTruthy()
    type(was, 'Enter')
  })

  it('chooses a colour with the arrows, one tab stop for the group', () => {
    open()
    const group = screen.getByRole('radiogroup', { name: tp.profileColor })
    const radios = within(group).getAllByRole('radio')
    const chosen = () => radios.findIndex((r) => r.getAttribute('aria-checked') === 'true')
    const first = chosen()
    expect(radios.filter((r) => r.tabIndex === 0)).toHaveLength(1)
    radios[first].focus()
    fireEvent.keyDown(radios[first], { key: 'ArrowRight' })
    expect(chosen()).toBe((first + 1) % radios.length)
    expect(document.activeElement).toBe(radios[chosen()])
    fireEvent.keyDown(radios[chosen()], { key: 'ArrowLeft' })
    expect(chosen()).toBe(first)
  })

  it('turns a setting from its words, and confirms it', () => {
    open()
    const was = prefs.get().skipIntro
    fireEvent.click(screen.getByText(tp.skipIntro))
    expect(prefs.get().skipIntro).toBe(!was)
    expect(screen.getByRole('status').textContent).toBe(tp.saved)
  })

  it('puts this device first, and asks before signing out all the others', async () => {
    open('#appareils')
    const rows = () => within(section()!).getAllByRole('listitem')
    expect(rows()[0].textContent).toContain(tp.thisDevice)
    expect(rows()).toHaveLength(4)
    fireEvent.click(screen.getByRole('button', { name: tp.disconnectOne(t.account.devices.demo.d2.name) }))
    await waitFor(() => expect(rows()).toHaveLength(3))
    fireEvent.click(screen.getByRole('button', { name: tp.disconnectOthers }))
    expect(rows()).toHaveLength(3)
    // The safe answer has the focus.
    expect(document.activeElement?.textContent).toBe(t.common.cancel)
    fireEvent.click(screen.getByRole('button', { name: tp.disconnectOthersConfirm(2) }))
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(screen.getByText(tp.alone)).toBeTruthy()
  })
})
