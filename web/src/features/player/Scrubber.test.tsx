// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { TitleDetail } from '../../data/titles'
import { Scrubber } from './Scrubber'

describe('Scrubber', () => {
  it('does not seek from a bar with no width (a hidden page)', () => {
    // jsdom lays nothing out: every box is 0 px wide, as in a hidden page.
    HTMLElement.prototype.setPointerCapture ??= () => {}
    HTMLElement.prototype.hasPointerCapture ??= () => true
    const onSeek = vi.fn()
    render(<Scrubber t={{} as TitleDetail} position={10} duration={600} chapters={[]} preview="time" onSeek={onSeek} />)
    const bar = screen.getByRole('slider')
    fireEvent.pointerDown(bar, { clientX: 40, pointerId: 1 })
    fireEvent.pointerMove(bar, { clientX: 80, pointerId: 1 })
    expect(onSeek).not.toHaveBeenCalled()
  })
})
