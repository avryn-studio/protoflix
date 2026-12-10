import { describe, expect, it } from 'vitest'
import { t } from '../../i18n'
import { ApiError } from '../../lib/api'
import { errorText } from '../../api/errors'
import { serverNameError, why } from './authErrors'

describe('serverNameError', () => {
  it('says the refusal from its stable code', () => {
    const e = new ApiError(422, 'validation_failed', 'x', 0, { server_name: 'something new in English' }, '', {
      error_codes: { server_name: 'server_name_too_long' },
    })
    expect(serverNameError(e)).toBe(t.auth.errors.serverNameLong)
  })

  it('falls back on the English of an older server', () => {
    const e = new ApiError(422, 'validation_failed', 'x', 0, { server_name: 'must not be empty' })
    expect(serverNameError(e)).toBe(t.auth.errors.serverNameEmpty)
  })

  it('leaves other refusals alone', () => {
    expect(serverNameError(new ApiError(403, 'forbidden', 'x'))).toBeNull()
  })
})

describe('a password refused over plain HTTP from outside (audit V1, 10.3)', () => {
  const e = new ApiError(403, 'https_required', 'From outside the home, a password goes only over HTTPS: put the server behind HTTPS, or ask its administrator.')
  it('is said on the sign-in screen, with what to do', () => {
    expect(why(e)).toBe(t.auth.errors.httpsRequired)
  })
  it('is said wherever else a password is asked (change, export, second factor)', () => {
    expect(errorText(e, 'accounts')).toBe(t.errors.shared.httpsRequired)
  })
})
