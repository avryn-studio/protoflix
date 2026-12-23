// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import { resetStore } from '../../api/store'
import * as dict from '../../i18n/dict'
import type { Module } from '../../lib/catalog'

const sent: unknown[] = []
const shared = (url = '') => ({
  provider: 'claude',
  feature: {
    settings: [
      { key: 'provider', type: 'choice', value: 'claude', options: [{ value: 'claude', label: 'Claude' }], label: 'Shared provider' },
      { key: 'claude_key', type: 'secret', has_value: false, label: 'Claude key' },
      { key: 'other_url', type: 'string', value: url, label: 'Address' },
      { key: 'other_model', type: 'string', value: '', label: 'Shared model' },
    ],
  },
})
let now = shared()

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (_: string, init: { method?: string; body?: unknown } = {}) => {
    if (init.method === 'PATCH') {
      sent.push(init.body)
      now = shared('http://127.0.0.1:1/v1')
    }
    return Promise.resolve(now)
  },
}))
vi.mock('./ModuleParts', () => ({
  Field: ({ s, onSave }: { s: { key: string }; onSave: (v: string) => void }) => <button onClick={() => onSave('typed')}>{s.key}</button>,
}))

const { BookTranslationSetup } = await import('./BookTranslationSetup')
const module = (provider: string, model = '') =>
  ({
    settings: [
      { key: 'provider', type: 'choice', value: provider },
      { key: 'claude_model', type: 'choice', value: 'claude-opus-5-6' },
      { key: 'other_model', type: 'string', value: model },
    ],
  }) as unknown as Module
const keys = (el: HTMLElement) => [...el.querySelectorAll('button')].map((b) => b.textContent)

beforeAll(async () => {
  for (const [name, load] of Object.entries(dict)) if (/^load\w+Text$/.test(name)) await (load as () => Promise<unknown>)()
})
beforeEach(() => {
  sent.length = 0
  now = shared()
  resetStore()
})
afterEach(cleanup)

it('asks for the key and address of the provider chosen, and is ready once they are there', async () => {
  const ready = vi.fn()
  const view = render(<BookTranslationSetup m={module('compatible', 'gemma')} onSet={async () => {}} onReady={ready} />)
  const address = await view.findByRole('button', { name: 'other_url' })
  expect(keys(view.container)).toEqual(['provider', 'other_model', 'other_url'])
  expect(ready).not.toHaveBeenCalled()
  fireEvent.click(address)
  await waitFor(() => expect(ready).toHaveBeenCalled())
  expect(sent).toEqual([{ settings: { other_url: 'typed' } }])
})

it("shows the subtitles' settings when the books follow them", async () => {
  const ready = vi.fn()
  const view = render(<BookTranslationSetup m={module('same')} onSet={async () => {}} onReady={ready} />)
  await view.findByRole('button', { name: 'claude_key' })
  expect(keys(view.container)).toEqual(['provider', 'provider', 'claude_key'])
  expect(ready).not.toHaveBeenCalled()
})
