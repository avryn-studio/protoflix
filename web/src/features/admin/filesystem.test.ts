import { describe, expect, it } from 'vitest'
import { filesystemLabel } from './filesystem'

describe('the server’s file system, said in French', () => {
  it('translates the kind and the disk, keeps the rest of the note', () => {
    expect(filesystemLabel('local (ssd)')).toBe('disque local (SSD)')
    expect(filesystemLabel('network (nfs)')).toBe('partage réseau (nfs)')
    expect(filesystemLabel('uncertain (9p)')).toBe('disque non identifié (9p)')
  })

  it('gives the kind alone when short, and something when nothing came', () => {
    expect(filesystemLabel('uncertain (9p)', true)).toBe('disque non identifié')
    expect(filesystemLabel(null)).toBe('disque local')
  })

  it('shows a word it does not know as it came', () => {
    expect(filesystemLabel('zfs pool')).toBe('zfs pool')
    expect(filesystemLabel('other (x)')).toBe('other (x)')
  })
})
