// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'

const calls: { path: string; body?: unknown }[] = []
let answer: (path: string, body?: unknown) => unknown = () => ({})

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { body?: unknown } = {}) => {
    calls.push({ path, body: init.body })
    try {
      return Promise.resolve(answer(path, init.body))
    } catch (e) {
      return Promise.reject(e)
    }
  },
}))

const { SecondFactorSettings } = await import('./SecondFactor')
const { t } = await import('../../i18n')
const ts = t.account.secondFactor

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
})

const CODES = ['aaaa-0001', 'aaaa-0002', 'aaaa-0003', 'aaaa-0004', 'aaaa-0005', 'aaaa-0006', 'aaaa-0007', 'aaaa-0008', 'aaaa-0009', 'aaaa-0010']

describe('double authentication in « Mon compte » (ADR 0060)', () => {
  it('turns on: password, QR code and key, a first code, then the recovery codes once', async () => {
    answer = (path) => {
      if (path === '/api/v1/me/second-factor') return { secret: 'JBSWY3DPEHPK3PXP', otpauth_uri: 'otpauth://totp/ProtoFlix:a%40example.test?issuer=ProtoFlix&secret=JBSWY3DPEHPK3PXP' }
      if (path === '/api/v1/me/second-factor/confirm') return { recovery_codes: CODES }
      return {}
    }
    render(<SecondFactorSettings on={false} />)
    expect(screen.getByText(ts.off)).toBeTruthy()
    fireEvent.click(screen.getByText(ts.enable))
    fireEvent.change(screen.getByLabelText(t.account.password.current), { target: { value: 'secret-pass' } })
    fireEvent.click(screen.getByText(t.common.continue))

    expect(await screen.findByRole('img', { name: ts.qrLabel })).toBeTruthy()
    expect(screen.getByText('JBSW Y3DP EHPK 3PXP')).toBeTruthy()
    fireEvent.change(screen.getByLabelText(ts.firstCode), { target: { value: '123456' } })
    fireEvent.click(screen.getByText(ts.turnOn))

    expect(await screen.findByText(ts.codesTitle)).toBeTruthy()
    for (const c of CODES) expect(screen.getByText(c)).toBeTruthy()
    const done = screen.getByText(t.common.done) as HTMLButtonElement
    expect(done.disabled).toBe(true)
    fireEvent.click(screen.getByLabelText(ts.noted))
    expect(done.disabled).toBe(false)
    expect(calls.map((c) => c.path)).toEqual(['/api/v1/me/second-factor', '/api/v1/me/second-factor/confirm', '/api/v1/me'])
    expect(calls[1].body).toEqual({ code: '123456' })
  })

  it('confirms the password first for a session opened by quick code, then asks again', async () => {
    let refused = false
    answer = (path) => {
      if (path === '/api/v1/me/second-factor/recovery-codes' && !refused) {
        refused = true
        throw new ApiError(403, 'forbidden', '')
      }
      if (path === '/api/v1/me/second-factor/recovery-codes') return { recovery_codes: CODES }
      return undefined
    }
    render(<SecondFactorSettings on />)
    fireEvent.click(screen.getByText(ts.newCodes))
    fireEvent.change(screen.getByLabelText(t.account.password.current), { target: { value: 'secret-pass' } })
    fireEvent.submit(screen.getByLabelText(t.account.password.current).closest('form')!)
    expect(await screen.findByText(ts.codesTitle)).toBeTruthy()
    expect(calls.map((c) => c.path)).toEqual(['/api/v1/me/second-factor/recovery-codes', '/api/v1/auth/confirm-password', '/api/v1/me/second-factor/recovery-codes'])
  })

  it('says a wrong password', async () => {
    answer = () => {
      throw new ApiError(401, 'invalid_credentials', '')
    }
    render(<SecondFactorSettings on />)
    fireEvent.click(screen.getByText(ts.disable))
    fireEvent.change(screen.getByLabelText(t.account.password.current), { target: { value: 'nope' } })
    fireEvent.submit(screen.getByLabelText(t.account.password.current).closest('form')!)
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(ts.passwordWrong))
  })
})
