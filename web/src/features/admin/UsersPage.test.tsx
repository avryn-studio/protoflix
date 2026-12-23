// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Member } from '../../lib/household'

const member = (id: string, role: Member['role'], owner: boolean): Member => ({
  id,
  name: id === 'acc_owner' ? 'Camille' : id === 'acc_me' ? 'Alex' : id === 'acc_other' ? 'Dominique' : 'Sam',
  email: `${id}@example.test`,
  hue: 'gray',
  role,
  pin: false,
  quickCodeAllowed: true,
  downloads: false,
  libraries: [],
  maxRating: 'all',
  remote: false,
  remoteQuality: 'original',
  quotaGb: 0,
  lastSeen: '',
  device: '',
  owner,
  secondFactor: true,
})

const members = [member('acc_owner', 'admin', true), member('acc_me', 'admin', false), member('acc_other', 'admin', false), member('acc_kid', 'child', false)]
const server = { members, invites: [], libraries: [], error: '', links: {}, update: vi.fn(), promote: vi.fn(() => Promise.resolve()), setDisabled: vi.fn(), invite: vi.fn(), revoke: vi.fn(), removeSecondFactor: vi.fn() }

vi.mock('../../lib/accounts', async (real) => ({ ...(await real<object>()), useAdminAccounts: () => server }))
vi.mock('../../lib/household', async (real) => ({ ...(await real<object>()), useCurrentMember: () => members[1] }))
vi.mock('../welcome/welcome', async (real) => ({ ...(await real<object>()), useWelcome: () => null, useWelcomeChecks: () => new Map() }))

// jsdom has no ResizeObserver: the role control's sliding pill measures with one.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

const { passwordResetApi } = await import('../../lib/accounts')
const { UsersPage } = await import('./UsersPage')
const { t } = await import('../../i18n')

const open = (id: string) =>
  render(
    <MemoryRouter initialEntries={[`/admin/utilisateurs?u=${id}`]}>
      <UsersPage />
    </MemoryRouter>,
  )

afterEach(cleanup)

describe('Utilisateurs, for an administrator who is not the owner (audit V1 § 1.1)', () => {
  it('shows the owner’s account without its actions', () => {
    open('acc_owner')
    const tu = t.manage.users
    expect(screen.getByText(tu.ownerOnly)).toBeTruthy()
    expect(screen.getAllByText(tu.owner).length).toBeGreaterThan(0)
    expect(screen.queryByText(tu.reset)).toBeNull()
    expect(screen.queryByText(tu.disableAsk)).toBeNull()
    expect(screen.queryByText(tu.secondFactorRemove)).toBeNull()
    // Role and rights: there, switched off.
    for (const radio of screen.getAllByRole('radio')) expect(radio.matches(':disabled')).toBe(true)
  })

  it('gives a code to another administrator, and nothing else (ADR 0056)', () => {
    open('acc_other')
    const tu = t.manage.users
    expect(screen.getByText(tu.ownerOnly)).toBeTruthy()
    expect(screen.getByText(tu.reset)).toBeTruthy()
    expect(screen.getByRole('button', { name: tu.resetCreate }).matches(':disabled')).toBe(false)
    expect(screen.queryByText(tu.disableAsk)).toBeNull()
    for (const radio of screen.getAllByRole('radio')) expect(radio.matches(':disabled')).toBe(true)
  })

  it('keeps every action on a member who is not an administrator', () => {
    open('acc_kid')
    const tu = t.manage.users
    expect(screen.queryByText(tu.ownerOnly)).toBeNull()
    expect(screen.getByText(tu.reset)).toBeTruthy()
    expect(screen.getByText(tu.disableAsk)).toBeTruthy()
    expect(screen.getAllByRole('radio').some((r) => !r.matches(':disabled'))).toBe(true)
  })

  it('asks for the password before making an administrator, or a code for one (audit 2026-12)', async () => {
    const tu = t.manage.users
    open('acc_kid')
    fireEvent.click(screen.getAllByRole('radio')[0])
    expect(server.update).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText(t.account.password.current), { target: { value: 'mine' } })
    fireEvent.click(screen.getByRole('button', { name: tu.promote }))
    expect(server.promote).toHaveBeenCalledWith('acc_kid', 'mine')
    cleanup()

    const create = vi.spyOn(passwordResetApi, 'create').mockResolvedValue({ code: 'AAAA', path: '/mot-de-passe#AAAA', expires_at: '2026-12-31T00:00:00Z' })
    open('acc_other')
    fireEvent.click(screen.getByRole('button', { name: tu.resetCreate }))
    expect(create).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText(t.account.password.current), { target: { value: 'mine' } })
    fireEvent.click(screen.getByRole('button', { name: tu.resetCreate }))
    expect(create).toHaveBeenCalledWith('acc_other', 'mine')
    expect(await screen.findByText('AAAA')).toBeTruthy()
  })

  it('takes a member’s double authentication off after a question (ADR 0060)', () => {
    open('acc_kid')
    const tu = t.manage.users
    fireEvent.click(screen.getByText(tu.secondFactorRemove))
    expect(server.removeSecondFactor).not.toHaveBeenCalled()
    expect(screen.getByText(tu.secondFactorConfirm('Sam'))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: tu.secondFactorRemove }))
    expect(server.removeSecondFactor).toHaveBeenCalledWith('acc_kid')
  })
})
