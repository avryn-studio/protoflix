import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { iconOf, surfaceIcon } from './icons'

describe('surfaceIcon', () => {
  it("draws a module's own paths, stroked like the built-in icons", () => {
    const Icon = surfaceIcon('music', ['M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20z', 'M12 9a3 3 0 1 0 0 6'])
    const svg = renderToStaticMarkup(createElement(Icon, { size: 16 }))
    expect(svg).toContain('viewBox="0 0 24 24"')
    expect(svg).toContain('width="16"')
    expect(svg).toContain('stroke="currentColor"')
    expect(svg.match(/<path /g)).toHaveLength(2)
    // The same drawing is one component.
    expect(surfaceIcon('music', ['M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20z', 'M12 9a3 3 0 1 0 0 6'])).toBe(Icon)
  })

  it('falls back on the built-in icon', () => {
    expect(surfaceIcon('music')).toBe(iconOf('music'))
    expect(surfaceIcon('music', [])).toBe(iconOf('music'))
  })
})
