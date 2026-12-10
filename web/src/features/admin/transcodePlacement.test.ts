import { describe, expect, it } from 'vitest'
import { effectiveOrder, mostPlaces, moveInOrder, parseMaxEncodes, withEnabled, withMaxEncodes, type Placement } from './transcodePlacement'

const base: Placement = { all_cards: true, reserve: true, processor: true }

describe('transcode placement', () => {
  it('shows the saved order, then what it leaves out, else the default one', () => {
    const default_order = ['vaapi:/dev/dri/renderD128', 'nvidia']
    expect(effectiveOrder({ settings: base, default_order })).toEqual(default_order)
    expect(effectiveOrder({ settings: { ...base, order: [] }, default_order })).toEqual(default_order)
    expect(effectiveOrder({ settings: { ...base, order: ['nvidia'] }, default_order })).toEqual(['nvidia', 'vaapi:/dev/dri/renderD128'])
  })

  it('moves one step, never past an end', () => {
    expect(moveInOrder(['a', 'b', 'c'], 1, -1)).toEqual(['b', 'a', 'c'])
    expect(moveInOrder(['a', 'b', 'c'], 1, 1)).toEqual(['a', 'c', 'b'])
    const same = ['a', 'b']
    expect(moveInOrder(same, 0, -1)).toBe(same)
    expect(moveInOrder(same, 1, 1)).toBe(same)
  })

  it('sets a chain aside and back, once', () => {
    const off = withEnabled(withEnabled(base, 'nvidia', false), 'nvidia', false)
    expect(off.disabled).toEqual(['nvidia'])
    expect(withEnabled(off, 'nvidia', true).disabled).toEqual([])
  })

  it('sets and clears a chain’s most conversions', () => {
    const set = withMaxEncodes(base, 'nvidia', 3)
    expect(set.max_encodes).toEqual({ nvidia: 3 })
    expect(withMaxEncodes(set, 'nvidia', null).max_encodes).toEqual({})
  })

  it('reads the number field as the server takes it', () => {
    expect(parseMaxEncodes('')).toBeNull()
    expect(parseMaxEncodes(' 4 ')).toBe(4)
    expect(parseMaxEncodes('0')).toBeUndefined()
    expect(parseMaxEncodes('65')).toBeUndefined()
    expect(parseMaxEncodes('2.5')).toBeUndefined()
    // Within what the bench measured the chain holding (ADR 0062).
    expect(parseMaxEncodes('8', 8)).toBe(8)
    expect(parseMaxEncodes('9', 8)).toBeUndefined()
    expect(mostPlaces({ max_places: 0 })).toBe(64)
    expect(mostPlaces({ max_places: 5 })).toBe(5)
  })
})
