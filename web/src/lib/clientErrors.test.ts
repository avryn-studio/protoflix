import { describe, expect, it } from 'vitest'
import { frameOf, isSkippedTransition, kindOf, screenOf, wherePattern } from './clientErrors'

describe('client errors', () => {
  it('sends the screen as a pattern, never its values', () => {
    expect(wherePattern('/titre/itm_01M8HBQMHWFG0TPVJKGHGAGA4X')).toBe('/titre/{x}')
    expect(wherePattern('/musique/artiste/Le%20Secret%20de%20Famille?x=1')).toBe('/musique/artiste/{x}')
    expect(wherePattern('/admin/serveur/erreurs')).toBe('/admin/serveur/erreurs')
    expect(wherePattern('/recherche#Dupont')).toBe('/recherche')
  })

  it('names an error by its type only', () => {
    expect(kindOf(new TypeError('x'))).toBe('TypeError')
    expect(kindOf('a string with Le Secret')).toBe('string')
    const odd = new Error('x')
    odd.name = 'Le Secret de Famille'
    expect(kindOf(odd)).toBe('Error')
  })

  it('keeps where the code failed, without the address', () => {
    const chrome = 'TypeError: x is undefined\n    at render (https://pf.example.home/assets/index-Bx9_k.js:1:23456)\n    at y (https://pf.example.home/assets/vendor-a1.js:2:3)'
    expect(frameOf(chrome)).toBe('assets/index-Bx9_k.js:1:23456')
    const firefox = 'render@http://192.168.1.20:8096/assets/TitlePage-Q2.js:4:17\n'
    expect(frameOf(firefox)).toBe('assets/TitlePage-Q2.js:4:17')
    expect(frameOf('at eval (eval at <anonymous>)')).toBe('')
  })

  it('says nothing of a page transition the next click cut short', () => {
    expect(isSkippedTransition(new DOMException('Transition was skipped', 'AbortError'))).toBe(true)
    expect(isSkippedTransition(new DOMException('The operation was aborted.', 'AbortError'))).toBe(false)
    expect(isSkippedTransition(new TypeError('transition is undefined'))).toBe(false)
  })

  it('names the screen by its declared route, not by its address', () => {
    expect(screenOf('titre/:id', '/titre/itm_42')).toBe('/titre/{x}')
    expect(screenOf('musique/artiste/:name', '/musique/artiste/muse')).toBe('/musique/artiste/{x}')
    expect(screenOf('admin/serveur/*', '/admin/serveur/erreurs')).toBe('/admin/serveur/{x}')
    expect(screenOf('', '/titre/itm_42')).toBe('/titre/{x}')
  })
})
