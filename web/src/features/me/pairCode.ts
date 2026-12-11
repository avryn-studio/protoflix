/**
 * A device's code as people type it: any case, spaces or dashes anywhere. Kept as the TV shows
 * it, two groups of four around a dash, so the eye compares the two screens sign by sign.
 * The server reads it the same way (identity.normalizePairingCode).
 */
export function formatPairCode(raw: string): string {
  const signs = raw.toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 8)
  return signs.length > 4 ? `${signs.slice(0, 4)}-${signs.slice(4)}` : signs
}

/** Whether all eight signs are there. */
export const pairCodeComplete = (code: string) => code.replace(/-/g, '').length === 8

/**
 * The code of a TV whose QR code sent someone to sign in first (the page to go back to is
 * /appareil?code=…): '' for /appareil without one, null for any other page.
 */
export const pendingDeviceCode = (to: string): string | null =>
  to.startsWith('/appareil') ? formatPairCode(new URLSearchParams(to.slice(to.indexOf('?') + 1 || to.length)).get('code') ?? '') : null
