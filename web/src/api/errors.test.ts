import { describe, expect, it } from 'vitest'
import { ApiError } from '../lib/api'
import { describeError, errorText, folderReason, planReason } from './errors'
// The server's decision engine, read as text: its reason codes are checked below.
import go from '../../../server/internal/playback/decide.go?raw'

const err = (status: number, code: string, message = 'raw server text', retryAfter = 0, fields: Record<string, string> = {}) =>
  new ApiError(status, code, message, retryAfter, fields)

describe('describeError', () => {
  it('says a network failure is worth retrying', () => {
    expect(describeError(new Error('boom'))).toEqual({ text: 'Le serveur n’a pas répondu.', retry: true })
    expect(describeError(err(0, 'network'))).toMatchObject({ retry: true })
  })

  it('gives the context its own sense of a shared code', () => {
    expect(errorText(err(403, 'forbidden'), 'browse')).toContain('Zone protégée')
    expect(errorText(err(403, 'forbidden'), 'downloads')).toContain('téléchargements ne sont pas autorisés')
    expect(errorText(err(403, 'forbidden'))).toContain('n’a pas le droit')
    expect(errorText(err(409, 'library_read_only'), 'general')).toContain('ReadWritePaths=')
  })

  it('never shows the server’s raw text for an unknown code', () => {
    const d = describeError(err(422, 'something_new', 'path escapes root'))
    expect(d.text).not.toContain('path escapes root')
    expect(d).toMatchObject({ code: 'something_new', retry: false })
    expect(describeError(err(503, 'something_new')).retry).toBe(true)
  })

  it('gives a server error its reference, never a refusal', () => {
    const id = '4f2a1c9e0b7d55aa66bb77cc88dd99ee'
    const d = describeError(new ApiError(500, 'internal', 'Internal server error', 0, {}, id))
    expect(d.reference).toBe('4f2a1c9e0b7d')
    expect(d.text).toContain('Référence : 4f2a1c9e0b7d')
    expect(describeError(new ApiError(403, 'forbidden', '', 0, {}, id)).reference).toBeUndefined()
    expect(describeError(new ApiError(500, 'internal', '')).text).not.toContain('Référence')
    // A full server: nothing went wrong, nothing to look up.
    const full = describeError(new ApiError(503, 'resources_exhausted', '', 0, {}, id), 'playback')
    expect(full.reference).toBeUndefined()
    expect(full.text).not.toContain('Référence')
  })

  it('tells the two library conflicts apart', () => {
    expect(errorText(err(409, 'conflict', 'a library needs at least one source; delete the library instead'), 'libraries')).toContain('au moins un dossier')
    expect(errorText(err(409, 'conflict', 'a library already has this name'), 'libraries')).toContain('porte déjà ce nom')
  })

  it('counts the wait of a rate limit in minutes', () => {
    expect(errorText(err(429, 'rate_limited', '', 125))).toContain('3 min')
    expect(errorText(err(429, 'rate_limited', '', 0))).toContain('1 min')
  })

  it('translates known password rules and hides unknown field texts', () => {
    expect(errorText(err(422, 'validation_failed', '', 0, { new_password: '8 characters at least' }), 'accounts')).toContain('8 caractères')
    expect(errorText(err(422, 'validation_failed', '', 0, { x: 'weird english' }), 'accounts')).not.toContain('weird english')
  })

  it('quotes Mega-Debrid as such', () => {
    expect(errorText(err(422, 'debrid_refused', 'Lien mort'), 'downloads')).toBe('Mega-Debrid indique : Lien mort')
  })

  it('marks playback refusals that will not change as final', () => {
    expect(describeError(err(503, 'hdr_tonemap_unavailable'), 'playback').retry).toBe(false)
    expect(describeError(err(503, 'resources_exhausted'), 'playback').retry).toBe(true)
  })
})

describe('folderReason', () => {
  it('is empty without a refusal, generic for an unknown code', () => {
    expect(folderReason(null, null)).toBeUndefined()
    expect(folderReason('whole_drive')).toContain('disque entier')
    expect(folderReason('new_reason', 'english')).toBe('Ce dossier ne peut pas être utilisé.')
  })
})

describe('planReason', () => {
  it('names the codec and the container for a person', () => {
    expect(planReason({ code: 'video_codec_unsupported', params: { codec: 'hevc' } })).toBe('Ce navigateur ne lit pas la vidéo HEVC : elle est convertie en H.264.')
    expect(planReason({ code: 'container_unsupported', params: { container: 'matroska' } }, 'device')).toContain('fichiers MKV')
  })

  it('says an unknown reason is one, keeping its code for whoever reports it', () => {
    expect(planReason({ code: 'future_reason' })).toBe('Une autre raison, que cette version de ProtoFlix ne sait pas encore dire (future_reason).')
  })
})

describe('playback reasons the server can give', () => {
  // Read from the server's decision engine itself: a reason added there and not here fails this test.
  const codes = [...new Set([...go.matchAll(/(?:add\(|Code:\s*|code\s*:?=\s*)"([a-z]+_[a-z_]+)"/g)].map((m) => m[1]))]

  it('are found in the engine', () => {
    expect(codes).toContain('output_limited_by_server')
    expect(codes.length).toBeGreaterThan(15)
  })

  it('are each said in words, never as their code', () => {
    const unsaid = codes.filter((code) => planReason({ code, track: 'video', params: { max_height: 1080 } }).includes(`(${code})`))
    expect(unsaid).toEqual([])
  })

  it('name the height the server keeps to', () => {
    expect(planReason({ code: 'output_limited_by_server', track: 'video', params: { max_height: 1080 } })).toContain('1080p')
  })
})
