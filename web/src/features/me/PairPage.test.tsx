// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'
import { formatPairCode, pairCodeComplete, pendingDeviceCode } from './pairCode'

const calls: { path: string; method?: string; body?: unknown }[] = []
let answer: (path: string) => unknown = () => ({ device_name: 'TV du salon' })

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string; body?: unknown } = {}) => {
    calls.push({ path, method: init.method, body: init.body })
    try {
      return Promise.resolve(answer(path))
    } catch (e) {
      return Promise.reject(e)
    }
  },
}))
vi.mock('../../lib/serverSession', async (real) => ({
  ...(await real<typeof import('../../lib/serverSession')>()),
  useMe: () => ({ id: 'acc_1', display_name: 'Camille' }),
}))

const { PairPage } = await import('./PairPage')
const { t } = await import('../../i18n')
const tp = t.account.pair

const open = (at: string) =>
  render(
    <MemoryRouter initialEntries={[at]}>
      <Routes>
        <Route path="/appareil" element={<PairPage />} />
      </Routes>
    </MemoryRouter>,
  )

afterEach(cleanup)
beforeEach(() => {
  calls.length = 0
  answer = () => ({ device_name: 'TV du salon' })
})

describe('a TV code as people type it', () => {
  it('forgives case, spaces and dashes, and writes it as the TV does', () => {
    expect(formatPairCode('jfjj bbry')).toBe('JFJJ-BBRY')
    expect(formatPairCode('JF-JJBB-RY')).toBe('JFJJ-BBRY')
    expect(formatPairCode('jfj')).toBe('JFJ')
    expect(formatPairCode('jfjjbbryxx')).toBe('JFJJ-BBRY')
    expect(pairCodeComplete('JFJJ-BBR')).toBe(false)
    expect(pairCodeComplete('JFJJ-BBRY')).toBe(true)
  })

  it('is kept through the sign-in when a TV’s QR code led there', () => {
    expect(pendingDeviceCode('/appareil?code=jfjj-bbry')).toBe('JFJJ-BBRY')
    expect(pendingDeviceCode('/appareil')).toBe('')
    expect(pendingDeviceCode('/films')).toBeNull()
  })
})

describe('/appareil', () => {
  it('opened by the TV’s QR code, asks one question and connects it', async () => {
    open('/appareil?code=jfjj-bbry')
    expect(screen.getByRole('heading', { name: tp.confirmTitle })).toBeTruthy()
    expect(screen.getByRole('img', { name: tp.codeLabel('JFJJ-BBRY') })).toBeTruthy()
    expect(screen.getByText(tp.confirmAs('Camille'))).toBeTruthy()
    // The device is named, and nothing is given before the person says yes.
    expect(await screen.findByText(tp.asks('TV du salon'))).toBeTruthy()
    expect(calls.map((c) => c.path)).toEqual(['/api/v1/me/pairings/lookup'])
    fireEvent.click(screen.getByRole('button', { name: tp.confirm }))
    expect(await screen.findByRole('heading', { name: tp.doneTitle('TV du salon') })).toBeTruthy()
    expect(calls.slice(1)).toEqual([{ path: '/api/v1/me/pairings', method: 'POST', body: { code: 'JFJJ-BBRY' } }])
  })

  it('says when the device asks from outside the home (audit 2026-12)', async () => {
    answer = () => ({ device_name: 'TV du salon', remote: true })
    open('/appareil?code=JFJJ-BBRY')
    expect((await screen.findByRole('status')).textContent).toContain(tp.asksRemote)
  })

  it('an expired code goes back to typing, saying why', async () => {
    answer = () => {
      throw new ApiError(404, 'not_found', 'Not found')
    }
    open('/appareil?code=JFJJBBRY')
    expect((await screen.findByRole('alert')).textContent).toBe(tp.unknown)
    expect(screen.getByRole('heading', { name: tp.title })).toBeTruthy()
  })

  it('« not the same code » leaves the code to be typed', () => {
    open('/appareil?code=JFJJ-BBRY')
    fireEvent.click(screen.getByRole('button', { name: tp.notSame }))
    expect((screen.getByLabelText(tp.code) as HTMLInputElement).value).toBe('')
  })

  it('without a QR code, the code typed loosely is sent as the TV shows it', async () => {
    open('/appareil')
    const field = screen.getByLabelText(tp.code) as HTMLInputElement
    const go = screen.getByRole('button', { name: tp.action }) as HTMLButtonElement
    expect(go.disabled).toBe(true)
    fireEvent.change(field, { target: { value: 'jfjj bbry' } })
    expect(field.value).toBe('JFJJ-BBRY')
    expect(go.disabled).toBe(false)
    fireEvent.click(go)
    expect(await screen.findByRole('heading', { name: tp.doneTitle('TV du salon') })).toBeTruthy()
    expect(calls[0].body).toEqual({ code: 'JFJJ-BBRY' })
  })
})
