// @vitest-environment jsdom
import { beforeEach, expect, test } from 'vitest'
import { putOffUpdate, putOffUpdateNow } from './updateLater'

beforeEach(() => localStorage.clear())

test('« Plus tard » holds a day, for that version only', () => {
  const now = Date.parse('2026-12-10T12:00:00Z')
  expect(putOffUpdate('1.2.0', now)).toBe(false)
  putOffUpdateNow('1.2.0', now)
  expect(putOffUpdate('1.2.0', now + 3_600_000)).toBe(true)
  expect(putOffUpdate('1.3.0', now + 3_600_000)).toBe(false)
  expect(putOffUpdate('1.2.0', now + 86_400_001)).toBe(false)
})
