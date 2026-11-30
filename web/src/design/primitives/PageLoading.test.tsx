// @vitest-environment jsdom
import { act, cleanup, render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PageLoading } from './PageLoading'

afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

describe('a page while it loads', () => {
  it('shows nothing for a quick answer, then its shape', () => {
    vi.useFakeTimers()
    const view = render(<PageLoading shape="list" />)
    const box = view.container.firstElementChild!
    expect(box.getAttribute('aria-busy')).toBe('true')
    expect(box.children.length).toBe(0)
    act(() => vi.advanceTimersByTime(400))
    expect(box.children.length).toBeGreaterThan(0)
  })

  it('says it is loading in the tab, not the former page’s name', () => {
    document.title = 'Connecter un appareil · ProtoFlix'
    render(<PageLoading shape="hero" retitle delay={0} />)
    expect(document.title).toMatch(/^Chargement|^Loading/)
  })
})
