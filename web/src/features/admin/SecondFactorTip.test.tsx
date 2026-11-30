// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

let me: { id: string; second_factor?: boolean } | null = null
let publicUrl = ''

vi.mock('../../lib/serverSession', () => ({ useMe: () => me }))
vi.mock('../welcome/welcome', async (real) => ({
  ...(await real<object>()),
  useWelcome: () => (publicUrl ? { public_url: publicUrl, message: '' } : null),
}))

const { SecondFactorTip } = await import('./SecondFactorTip')
const { t } = await import('../../i18n')
const tt = t.server.overview.secondFactorTip

const show = () =>
  render(
    <MemoryRouter>
      <SecondFactorTip />
    </MemoryRouter>,
  )

afterEach(cleanup)
beforeEach(() => {
  localStorage.clear()
  publicUrl = ''
})

describe('the overview’s double authentication tip (ADR 0060)', () => {
  it('shows when the server answers from the Internet and the admin has none', () => {
    me = { id: 'acc_me', second_factor: false }
    publicUrl = 'https://films.example.org'
    show()
    expect(screen.getByText(tt.text)).toBeTruthy()
    expect(screen.getByRole('link', { name: new RegExp(tt.action) }).getAttribute('href')).toBe('/compte#connexion')
  })

  it('stays quiet at home, once on, or on an older server', () => {
    me = { id: 'acc_me', second_factor: false }
    show()
    expect(screen.queryByText(tt.text)).toBeNull()
    cleanup()
    publicUrl = 'https://films.example.org'
    me = { id: 'acc_me', second_factor: true }
    show()
    expect(screen.queryByText(tt.text)).toBeNull()
    cleanup()
    me = { id: 'acc_me' }
    show()
    expect(screen.queryByText(tt.text)).toBeNull()
  })

  it('does not come back once set aside', () => {
    me = { id: 'acc_me', second_factor: false }
    publicUrl = 'https://films.example.org'
    show()
    fireEvent.click(screen.getByRole('button', { name: tt.dismiss }))
    expect(screen.queryByText(tt.text)).toBeNull()
    cleanup()
    show()
    expect(screen.queryByText(tt.text)).toBeNull()
  })
})
