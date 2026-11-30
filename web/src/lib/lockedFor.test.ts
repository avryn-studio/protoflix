import { describe, expect, it } from 'vitest'
import type { Member } from './household'
import { lockedFor } from './accounts'

const member = (id: string, role: Member['role'], owner?: boolean): Member => ({
  id,
  name: id,
  email: `${id}@example.test`,
  hue: '#888',
  role,
  pin: false,
  quickCodeAllowed: true,
  downloads: false,
  libraries: [],
  maxRating: 'all',
  remote: false,
  remoteQuality: 'original',
  quotaGb: 0,
  lastSeen: '',
  device: '',
  ...(owner !== undefined ? { owner } : {}),
})

describe('another administrator’s account (audit V1 § 1.1)', () => {
  const owner = member('owner', 'admin', true)
  const admin = member('admin', 'admin', false)
  const adult = member('adult', 'adult', false)
  const all = [owner, admin, adult]

  it('is locked for an administrator who is not the owner', () => {
    expect(lockedFor(owner, 'admin', all)).toBe(true)
  })

  it('stays open to the owner, on oneself, and on a member who is not an administrator', () => {
    expect(lockedFor(admin, 'owner', all)).toBe(false)
    expect(lockedFor(admin, 'admin', all)).toBe(false)
    expect(lockedFor(adult, 'admin', all)).toBe(false)
  })

  it('stays open when the server does not say who the owner is (it refuses by itself)', () => {
    const older = [member('a', 'admin'), member('b', 'admin')]
    expect(lockedFor(older[0], 'b', older)).toBe(false)
  })
})
