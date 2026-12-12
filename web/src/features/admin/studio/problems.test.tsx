// @vitest-environment jsdom
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { problemsOf } from './problems'
import { CheckPill } from './Toolbar'
import type { Check, Manifest } from './api'

afterEach(cleanup)

const manifest = (why: string) => ({ id: 'x.feed', name: 'Flux', capabilities: { network_hosts: [{ host: 'protoflix.club', why }] } }) as unknown as Manifest
const refused = { nodes: {}, manifest_error: 'manifest: say why protoflix.club is contacted, in 200 characters at most' } as unknown as Check

describe('an address nobody explained', () => {
  it('is named, with the field to fill', () => {
    const [p, ...others] = problemsOf(refused, undefined, manifest(''))
    expect(others).toEqual([])
    expect(p.why.text).toContain('protoflix.club')
    expect(p).toMatchObject({ tab: 'module', field: 'why-protoflix.club' })
  })

  it('never shows the server’s English, even when the field has just been filled', () => {
    const [p] = problemsOf(refused, undefined, manifest('lire le flux'))
    expect(p.why.text).not.toContain('manifest')
  })
})

describe('the pill', () => {
  it('opens its list out of the header, which would cut it, and leads to the field', () => {
    const go = vi.fn()
    const problems = problemsOf(refused, undefined, manifest(''))
    const { container, getByRole, getByText } = render(<CheckPill check={refused} problems={problems} onGo={go} nameOf={() => ''} />)
    fireEvent.click(getByRole('button', { name: '1 problème' }))
    const list = getByRole('region')
    expect(container.contains(list)).toBe(false)
    // A press inside the list does not close it before the click.
    const lead = getByText('Remplir ce champ')
    fireEvent.pointerDown(lead)
    fireEvent.click(lead)
    expect(go).toHaveBeenCalledWith(problems[0])
  })
})
