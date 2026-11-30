import { describe, expect, it } from 'vitest'
import { explain } from './explain'

const names = { card: (id: string) => ({ get: 'Requête HTTP', parse: 'Lire un flux RSS' })[id] ?? id, kind: (k: string) => k }

describe('the check said again for an author', () => {
  it('names the pin in French, and says what to do', () => {
    const w = explain({ code: 'unlinked', message: 'input "text" needs a link or a value' }, names)
    expect(w.text).toBe('L’entrée « texte » est vide.')
    expect(w.fix).toContain('Reliez-y')
  })

  it('says the types the author knows', () => {
    const w = explain({ code: 'type', message: 'input "text" takes text, not date' }, names)
    expect(w.text).toBe('L’entrée « texte » attend texte, elle reçoit date.')
  })

  it('names the cards by their titles', () => {
    const w = explain({ code: 'flow', message: 'it reads a value of get, which has not run when parse starts it' }, names)
    expect(w.text).toContain('« Requête HTTP »')
    expect(w.fix).toContain('« Lire un flux RSS »')
  })

  it('keeps the server’s words as a detail when it does not know the message', () => {
    const w = explain({ code: 'host', message: 'something new' }, names)
    expect(w.text).toBe('Une adresse contactée ne va pas.')
    expect(w.detail).toBe('something new')
  })
})
