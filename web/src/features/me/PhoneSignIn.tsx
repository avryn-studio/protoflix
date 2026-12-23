import { QrCode, Smartphone } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'
import { api } from '../../lib/api'
import { encodeQr, qrPath } from '../../lib/qr'
import { serverAddress, signInUri } from '../../lib/phoneSignIn'
import styles from './PhoneSignIn.module.css'

type Link = { id: string; token: string; expires_at: string; lan_urls: string[] }
type LinkState = { state: 'pending' | 'used' | 'expired'; device_name?: string }

// A code nobody scans is renewed a few times, then left: an open tab does not hand out links all day.
const RENEWALS = 5
const POLL_MS = 2000

function clock(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

/**
 * Signs in a phone without a password: a QR code of a one-use link, renewed as it expires.
 * `bare`: inside a card that already says what it is (the devices page), only the button.
 */
export function PhoneSignIn({ onUsed, bare }: { onUsed?: () => void; bare?: boolean }) {
  const tp = t.account.phone
  const [open, setOpen] = useState(false)
  const [link, setLink] = useState<Link | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [usedBy, setUsedBy] = useState<string | null>(null)
  const [stopped, setStopped] = useState(false)
  const [now, setNow] = useState(() => Date.now())
  const renewals = useRef(0)

  const create = useCallback(() => {
    setBusy(true)
    setError('')
    api<Link>('/api/v1/me/sign-in-links', { method: 'POST' })
      .then((l) => {
        setLink(l)
        setNow(Date.now())
      })
      .catch((e) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }, [])

  const start = () => {
    renewals.current = 0
    setOpen(true)
    setUsedBy(null)
    setStopped(false)
    create()
  }

  // The countdown, and the renewal when it runs out (not in a hidden tab, where nobody scans).
  const expires = link ? Date.parse(link.expires_at) : 0
  useEffect(() => {
    if (!link || usedBy !== null || stopped) return
    const tick = window.setInterval(() => {
      const n = Date.now()
      setNow(n)
      if (n < expires) return
      window.clearInterval(tick)
      if (document.hidden || renewals.current >= RENEWALS) {
        setStopped(true)
        return
      }
      renewals.current++
      create()
    }, 1000)
    return () => window.clearInterval(tick)
  }, [link, expires, usedBy, stopped, create])

  // Whether a phone used it.
  useEffect(() => {
    if (!link || usedBy !== null || stopped) return
    const poll = window.setInterval(() => {
      api<LinkState>(`/api/v1/me/sign-in-links/${encodeURIComponent(link.id)}`)
        .then((s) => {
          if (s.state === 'used') {
            setUsedBy(s.device_name ?? '')
            onUsed?.()
          }
        })
        .catch(() => {}) // the next poll, or the renewal, will tell
    }, POLL_MS)
    return () => window.clearInterval(poll)
  }, [link, usedBy, stopped, onUsed])

  const address = link ? serverAddress(window.location.origin, window.location.hostname, link.lan_urls) : null
  const qr = useMemo(() => {
    if (!link || !address) return null
    const code = encodeQr(signInUri(address, link.token))
    return { path: qrPath(code), size: code.size + 8 } // with its quiet zone, 4 modules a side
  }, [link, address])

  if (!open && bare)
    return (
      <Button icon={<QrCode size={16} aria-hidden="true" />} onClick={start}>
        {tp.open}
      </Button>
    )
  if (!open) {
    return (
      <div className={styles.closed}>
        <span className={styles.closedIcon} aria-hidden="true">
          <Smartphone size={20} strokeWidth={1.7} />
        </span>
        <span className={styles.closedText}>
          <strong>{tp.title}</strong>
          <span>{tp.pitch}</span>
        </span>
        <Button variant="secondary" icon={<QrCode size={16} aria-hidden="true" />} onClick={start}>
          {tp.open}
        </Button>
      </div>
    )
  }

  return (
    <div className={styles.panel}>
      {usedBy !== null ? (
        <>
          <p role="status">{tp.done(usedBy)}</p>
          <div className={styles.actions}>
            <Button variant="secondary" size="sm" onClick={start}>
              {tp.another}
            </Button>
            <Button variant="ghost" size="sm" onClick={() => setOpen(false)}>
              {tp.hide}
            </Button>
          </div>
        </>
      ) : (
        <>
          <p className={styles.lead}>{tp.lead}</p>
          <div className={styles.body}>
            <div className={styles.code} data-faded={stopped ? '' : undefined}>
              {qr ? (
                <svg viewBox={`0 0 ${qr.size} ${qr.size}`} role="img" aria-label={tp.qrLabel} shapeRendering="crispEdges">
                  <rect width={qr.size} height={qr.size} fill="white" />
                  <path d={qr.path} fill="black" />
                </svg>
              ) : (
                busy && <span className={styles.wait} aria-hidden="true" />
              )}
            </div>
            <div className={styles.side}>
              {error && <p role="alert" className={styles.error}>{error}</p>}
              {link && !address && <p className={styles.error}>{tp.noAddress}</p>}
              {link && address && !stopped && <p className={styles.hint}>{tp.expiresIn(clock(expires - now))}</p>}
              {link && address && <p className={styles.hint}>{tp.server(address)}</p>}
              {stopped && <p className={styles.hint}>{tp.stopped}</p>}
              <div className={styles.actions}>
                {(stopped || error) && (
                  <Button variant="secondary" size="sm" busy={busy} onClick={start}>
                    {tp.renew}
                  </Button>
                )}
                <Button variant="ghost" size="sm" onClick={() => setOpen(false)}>
                  {tp.hide}
                </Button>
              </div>
            </div>
          </div>
        </>
      )}
    </div>
  )
}
