import { Check, Copy } from 'lucide-react'
import { useMemo, useState } from 'react'
import { encodeQr, qrPath } from '../../lib/qr'
import { onPublic, welcomeText } from './welcome'
import type { Welcome } from './welcome'
import styles from './InviteShare.module.css'

/**
 * An invitation ready to send (ADR 0040): the link on the public address, as
 * a QR code and inside a message with the administrator's word.
 */
export function InviteShare({ link, from, info }: { link: string; from: string; info: Welcome }) {
  const tw = welcomeText()
  const url = onPublic(link, info)
  const message = tw.message(from, info.message, url)
  const [copied, setCopied] = useState<'message' | 'link' | null>(null)
  const qr = useMemo(() => {
    try {
      const code = encodeQr(url)
      return { path: qrPath(code), size: code.size + 8 }
    } catch {
      return null // a link too long for a QR code: the message is enough
    }
  }, [url])

  const copy = (what: 'message' | 'link') => {
    void navigator.clipboard?.writeText(what === 'message' ? message : url)
    setCopied(what)
    window.setTimeout(() => setCopied(null), 1600)
  }

  return (
    <div className={styles.share}>
      {qr && (
        <svg className={styles.qr} viewBox={`0 0 ${qr.size} ${qr.size}`} role="img" aria-label={tw.qrLabel} shapeRendering="crispEdges">
          <rect width={qr.size} height={qr.size} fill="white" />
          <path d={qr.path} fill="black" />
        </svg>
      )}
      <div className={styles.body}>
        <p className={styles.title}>{tw.shareTitle}</p>
        <p className={styles.quiet}>{tw.shareLead}</p>
        <textarea className={styles.message} readOnly value={message} rows={6} aria-label={tw.shareTitle} onFocus={(e) => e.currentTarget.select()} />
        <div className={styles.buttons}>
          <button type="button" className={styles.btn} data-primary onClick={() => copy('message')}>
            {copied === 'message' ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
            {copied === 'message' ? tw.copied : tw.copyMessage}
          </button>
          <button type="button" className={styles.btn} onClick={() => copy('link')}>
            {copied === 'link' ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
            {copied === 'link' ? tw.copied : tw.copyLink}
          </button>
        </div>
        <p className={styles.fine}>{tw.linkOnce}</p>
      </div>
    </div>
  )
}
