/* The QR code that signs a phone in (PhoneSignIn, and the app's SignIn.kt reading it). */

/** The address the phone reaches the server at: this page's, unless it is the server's own machine. */
export function serverAddress(origin: string, hostname: string, lan: string[]): string | null {
  const loopback = hostname === 'localhost' || hostname === '127.0.0.1' || hostname === '[::1]' || hostname.endsWith('.localhost')
  return loopback ? (lan[0] ?? null) : origin
}

/** What the QR code says; the app reads it (apps/mobile, SignIn.kt). */
export function signInUri(server: string, token: string): string {
  // i18n-ignore: a link, not text
  return `protoflix://signin?server=${encodeURIComponent(server)}&token=${encodeURIComponent(token)}`
}
