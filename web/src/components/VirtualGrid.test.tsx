// @vitest-environment jsdom
import { cleanup, render } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { VirtualGrid } from './VirtualGrid'

afterEach(cleanup)

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver

const ids = (n: number) => Array.from({ length: n }, (_, i) => `t${i}`)

const grid = (items: string[]) => (
  <VirtualGrid items={items} keyOf={(x) => x} renderItem={(x) => <span>{x}</span>} className="g" minItemWidth={176} gapX={18} gapY={22} ratio={1.5} />
)

describe('VirtualGrid', () => {
  it('draws every card of a small catalogue', () => {
    const { container } = render(grid(ids(120)))
    expect(container.querySelectorAll('li')).toHaveLength(120)
  })

  it('mounts only the rows near the screen of a large one, and keeps its height', () => {
    const { container } = render(grid(ids(5000)))
    const li = container.querySelectorAll('li')
    expect(li.length).toBeGreaterThan(0)
    expect(li.length).toBeLessThan(100)
    expect(li[0].textContent).toBe('t0')
    const ul = container.querySelector('ul')!
    // What is not mounted is stood in for by padding, so the page keeps its scroll length.
    expect(parseFloat(ul.style.paddingBottom)).toBeGreaterThan(100_000)
  })
})
