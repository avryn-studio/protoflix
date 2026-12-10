import { errorText } from '../../api/errors'
import { t } from '../../i18n'
import { ApiError } from '../../lib/api'

/*
 * The server's refusals at the door (sign-in, first run, invitation), said for a
 * person, and the field each one is about.
 */

/** The server's field messages (in English), said in the language shown. */
const fieldText = (): Record<string, string> => ({
  // i18n-ignore: the server's message, the key
  '8 characters at least': t.auth.errors.passwordShort,
  // i18n-ignore: the server's message, the key
  'too common or too easy to guess': t.auth.errors.passwordWeak,
  // i18n-ignore: the server's message, the key
  '256 characters at most': t.auth.errors.passwordLong,
  // i18n-ignore: the server's message, the key
  'must differ from the email': t.auth.errors.passwordIsEmail,
  // i18n-ignore: the server's message, the key
  'invalid address': t.auth.errors.emailInvalid,
  // i18n-ignore: the server's message, the key
  '1 to 64 characters': t.auth.errors.nameLength,
  // i18n-ignore: the server's message, the key
  'must not be empty': t.auth.errors.serverNameEmpty,
  // i18n-ignore: the server's message, the key
  'at most 60 characters': t.auth.errors.serverNameLong,
  // i18n-ignore: the server's message, the key
  'must not contain control characters': t.auth.errors.serverNameControl,
})

/** The server name's stable refusal codes (error_codes), said in the language shown. */
const serverNameCodes = (): Record<string, string> => ({
  server_name_empty: t.auth.errors.serverNameEmpty,
  server_name_too_long: t.auth.errors.serverNameLong,
  server_name_control_characters: t.auth.errors.serverNameControl,
})

/** A refused server name (setup, or its change in the console), said for a person: by its code, else by the
 *  English of an older server. */
export function serverNameError(e: unknown) {
  if (!(e instanceof ApiError) || e.code !== 'validation_failed' || !e.fields.server_name) return null
  const codes = e.body.error_codes as Record<string, string> | undefined
  const byCode = codes?.server_name ? serverNameCodes()[codes.server_name] : undefined
  return byCode ?? fieldText()[e.fields.server_name] ?? e.fields.server_name
}

/** A refusal said for a person at the door; anything else as the app says it elsewhere. */
export function why(e: unknown) {
  const te = t.auth.errors
  if (!(e instanceof ApiError)) return te.noServer
  switch (e.code) {
    case 'invalid_credentials':
      return te.invalidCredentials
    case 'setup_token_invalid':
      return te.setupToken
    case 'quick_code_locked':
      return te.quickCodeLocked
    case 'rate_limited':
      return te.rateLimited(Math.max(1, Math.ceil(e.retryAfter / 60)))
    case 'remote_access_denied':
      return te.remoteDenied
    case 'https_required':
      return te.httpsRequired
    case 'quick_code_not_allowed':
      return te.quickCodeNotAllowed
    case 'validation_failed': {
      const field = Object.values(e.fields)[0] ?? e.message
      return fieldText()[field] ?? field
    }
    default:
      return errorText(e, 'accounts')
  }
}

/** The challenge a password sign-in gave instead of a session (ADR 0060), or null. */
export function challengeOf(e: unknown): string | null {
  if (!(e instanceof ApiError) || e.code !== 'second_factor_required') return null
  return typeof e.body.challenge === 'string' ? e.body.challenge : null
}

export type AccountField = 'code' | 'server' | 'name' | 'email' | 'password' | 'confirm'

/** Which field a refusal is about: shown under it, not at the foot of the form. */
export function refusedField(e: unknown): AccountField | null {
  if (!(e instanceof ApiError)) return null
  if (e.code === 'setup_token_invalid') return 'code'
  if (e.code === 'email_taken') return 'email'
  if (e.code !== 'validation_failed') return null
  const key = Object.keys(e.fields)[0]
  return key === 'display_name' ? 'name' : key === 'email' ? 'email' : key === 'password' ? 'password' : key === 'server_name' ? 'server' : null
}
