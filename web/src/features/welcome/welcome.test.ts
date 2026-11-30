// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { isHomeAddress, onPublic, publicBase, verdictOf } from './welcome'

describe('welcome of friends and family', () => {
  it('says what a connection allows', () => {
    expect(verdictOf(80_000_000)).toBe('uhd')
    expect(verdictOf(20_000_000)).toBe('fhd')
    expect(verdictOf(7_000_000)).toBe('hd')
    expect(verdictOf(2_000_000)).toBe('low')
  })

  it('puts links on the public address when one is set', () => {
    const here = window.location.origin
    expect(onPublic(`${here}/invitation/abc`, { public_url: 'https://films.exemple.fr', message: '' })).toBe('https://films.exemple.fr/invitation/abc')
    expect(onPublic(`${here}/invitation/abc`, { public_url: '', message: '' })).toBe(`${here}/invitation/abc`)
    expect(publicBase(null)).toBe(here)
  })
})

describe('isHomeAddress', () => {
  it('knows the addresses that only work at home', () => {
    for (const h of ['192.168.1.134', '10.0.0.2', '172.20.1.1', '127.0.0.1', 'localhost', 'pixel6.local', 'box.lan', '[::1]', 'fd12:3456::1', '100.101.102.103'])
      expect(isHomeAddress(h), h).toBe(true)
    for (const h of ['pf.klarvi.app', '93.184.216.34', '172.32.0.1', '8.8.8.8', 'example.com'])
      expect(isHomeAddress(h), h).toBe(false)
  })
})
