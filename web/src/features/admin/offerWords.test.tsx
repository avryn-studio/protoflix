// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { t } from '../../i18n'
import { OfferCapabilities } from './OfferCapabilities'
import { addedLabel } from './offerWords'

const ts = t.server.modules.store
const ta = t.server.modules.apps

afterEach(cleanup)

describe('where a module shows, before the yes (audit V1, 5.2)', () => {
  it('lists each surface with its place and who sees it', () => {
    render(<OfferCapabilities official={false} caps={{ network: [], surfaces: [{ name: 'row', placement: 'home', audience: 'everyone' }, { name: 'btn', placement: 'title.action', audience: 'admins' }] }} />)
    expect(screen.getByText(ta.placements.home)).toBeTruthy()
    expect(screen.getByText(ts.seenBy(ta.audiences.everyone))).toBeTruthy()
    expect(screen.getByText(ta.placements['title.action'])).toBeTruthy()
    expect(screen.getByText(ts.seenBy(ta.audiences.admins))).toBeTruthy()
  })

  it('says what an update adds to where it shows, and what the Internet receives', () => {
    expect(addedLabel('surface:notes')).toBe(ts.addedSurface('notes'))
    expect(addedLabel('surface:notes ← home/everyone')).toBe(ts.addedSurfaceMoved('notes', ta.placements.home, ta.audiences.everyone))
    expect(addedLabel('network.public ← viewing')).toBe(ts.addedSends(ts.publicHost, ts.viewing))
    expect(addedLabel('network.configured ← account')).toBe(ts.addedSends(ts.configuredHost, ts.account))
  })
})
