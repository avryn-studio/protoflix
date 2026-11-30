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

const { SecondFactorForm } = await import('./SecondFactor')
const { challengeOf } = await import('./authErrors')
const { t } = await import('../../i18n')

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
  answer = () => ({})
})

const type = (value: string) => fireEvent.change(screen.getByRole('textbox'), { target: { value } })

describe('a sign-in’s second step (ADR 0060)', () => {
  it('reads the challenge from the server’s refusal, and nothing else', () => {
    expect(challengeOf(new ApiError(401, 'second_factor_required', '', 0, {}, '', { challenge: 'ch_1', expires_at: 'x' }))).toBe('ch_1')
    expect(challengeOf(new ApiError(401, 'invalid_credentials', ''))).toBeNull()
    expect(challengeOf(new Error('x'))).toBeNull()
  })

  it('sends six digits as soon as they are typed, with the challenge', async () => {
    const signedIn = vi.fn()
    render(<SecondFactorForm challenge="ch_1" onSignedIn={signedIn} onExpired={vi.fn()} />)
    type('12a34')
    expect(calls).toHaveLength(0)
    type('123456')
    await waitFor(() => expect(signedIn).toHaveBeenCalled())
    expect(calls[0]).toEqual({ path: '/api/v1/auth/second-factor', body: { challenge: 'ch_1', code: '123456', session_mode: 'cookie' } })
  })

  it('says a wrong code, and asks again', async () => {
    answer = () => {
      throw new ApiError(401, 'second_factor_invalid', '')
    }
    render(<SecondFactorForm challenge="ch_1" onSignedIn={vi.fn()} onExpired={vi.fn()} />)
    type('000000')
    expect(await screen.findByRole('alert')).toHaveProperty('textContent', t.auth.secondFactor.invalid)
    expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('')
  })

  it('goes back to the password when the challenge is spent', async () => {
    answer = () => {
      throw new ApiError(401, 'second_factor_expired', '')
    }
    const expired = vi.fn()
    render(<SecondFactorForm challenge="ch_1" onSignedIn={vi.fn()} onExpired={expired} />)
    type('000000')
    await waitFor(() => expect(expired).toHaveBeenCalledWith(t.auth.secondFactor.expired))
  })

  it('takes a recovery code instead, sent with the button', async () => {
    render(<SecondFactorForm challenge="ch_1" onSignedIn={vi.fn()} onExpired={vi.fn()} />)
    fireEvent.click(screen.getByText(t.auth.secondFactor.useRecovery))
    type('k7qm-2xpa')
    expect(calls).toHaveLength(0)
    fireEvent.click(screen.getByText(t.auth.secondFactor.submit))
    await waitFor(() => expect(calls[0]?.body).toMatchObject({ code: 'k7qm-2xpa' }))
  })
})
