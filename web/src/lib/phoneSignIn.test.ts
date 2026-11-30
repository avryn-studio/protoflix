import { describe, expect, it } from 'vitest'
import { serverAddress, signInUri } from './phoneSignIn'

describe('phone sign-in link', () => {
  it('sends the phone to the address it can reach', () => {
    expect(serverAddress('http://192.168.1.20:8096', '192.168.1.20', [])).toBe('http://192.168.1.20:8096')
    expect(serverAddress('http://localhost:8096', 'localhost', ['http://192.168.1.20:8096'])).toBe('http://192.168.1.20:8096')
    expect(serverAddress('http://127.0.0.1:8096', '127.0.0.1', [])).toBeNull()
  })

  it('carries the server and the token', () => {
    const u = new URL(signInUri('http://192.168.1.20:8096', 'a-b_c'))
    expect(u.protocol).toBe('protoflix:')
    expect(u.searchParams.get('server')).toBe('http://192.168.1.20:8096')
    expect(u.searchParams.get('token')).toBe('a-b_c')
  })
})
