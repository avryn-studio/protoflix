/*
 * The recovery key of the encrypted backups (ADR 0070), drawn here and never
 * given by the server: 160 random bits in Crockford's base32, then 20 bits of
 * CRC-32 that show a typing mistake. Written as internal/backup/key.go reads
 * it: both tests hold the same key.
 */

const ALPHABET = '0123456789ABCDEFGHJKMNPQRSTVWXYZ' // i18n-ignore: base32 alphabet

function crc32(bytes: Uint8Array): number {
  let crc = 0xffffffff
  for (const b of bytes) {
    crc ^= b
    for (let i = 0; i < 8; i++) crc = crc & 1 ? (crc >>> 1) ^ 0xedb88320 : crc >>> 1
  }
  return (crc ^ 0xffffffff) >>> 0
}

export function formatRecoveryKey(secret: Uint8Array): string {
  let bits = ''
  for (const b of secret) bits += b.toString(2).padStart(8, '0')
  bits += (crc32(secret) & 0xfffff).toString(2).padStart(20, '0')
  const groups = ['PFR1']
  for (let i = 0; i < bits.length; i += 20) {
    let g = ''
    for (let j = i; j < i + 20; j += 5) g += ALPHABET[parseInt(bits.slice(j, j + 5), 2)]
    groups.push(g)
  }
  return groups.join('-')
}

/** A new key. getRandomValues also works over plain HTTP, at home. */
export const newRecoveryKey = () => formatRecoveryKey(crypto.getRandomValues(new Uint8Array(20)))

/** Whether what was typed is the key's last group: proof that it was written down. */
export function lastGroupMatches(key: string, typed: string): boolean {
  const plain = typed.toUpperCase().replace(/[\s-]/g, '').replace(/O/g, '0').replace(/[IL]/g, '1')
  return plain === key.slice(-4)
}
