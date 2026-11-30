import { Check, Copy, Download, Gauge, Laptop, MonitorSmartphone, Smartphone, Tv } from 'lucide-react'
import { useState } from 'react'
import { Link, Navigate } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { formatBitrate } from '../../i18n'
import { useActiveModules } from '../../lib/catalog'
import { useServerSession } from '../../lib/serverSession'
import { measureLink, publicBase, recordSpeed, useWelcome, verdictOf, WELCOME, welcomeText } from './welcome'
import type { Device } from './welcome'
import styles from './Welcome.module.css'

const deviceIcon = {
  tv: Tv,
  phone: Smartphone,
  computer: Laptop,
  other: MonitorSmartphone,
}
const DEVICES: Device[] = ['tv', 'phone', 'computer', 'other']

/** Guess of the device the page is opened on, to start the guide there. */
function guess(): Device {
  const ua = navigator.userAgent
  if (/Android/i.test(ua)) return /TV|AFT|BRAVIA/i.test(ua) ? 'tv' : 'phone'
  if (/iPhone|iPad/i.test(ua)) return 'other'
  return 'computer'
}

type Speed = { state: 'idle' } | { state: 'running' } | { state: 'failed' } | { state: 'done'; bps: number; rttMs: number }

/**
 * Where a newcomer lands after accepting an invitation (ADR 0040): the word of
 * whoever invites, a measure of the connection kept for the administrator, and
 * the steps for the device they will watch on.
 */
export function WelcomePage() {
  const tw = welcomeText()
  const session = useServerSession()
  const active = useActiveModules()
  const info = useWelcome()
  const [device, setDevice] = useState<Device>(guess)
  const [speed, setSpeed] = useState<Speed>({ state: 'idle' })
  const [copied, setCopied] = useState(false)
  const address = publicBase(info)

  if (session.state === 'signed_in' && !active.has(WELCOME)) return <Navigate to="/" replace />

  const measure = async () => {
    setSpeed({ state: 'running' })
    const r = await measureLink()
    if (!r) {
      setSpeed({ state: 'failed' })
      return
    }
    setSpeed({ state: 'done', ...r })
    void recordSpeed(r.bps, r.rttMs, device)
  }

  const copyAddress = () => {
    void navigator.clipboard?.writeText(address)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1600)
  }

  const DevIcon = deviceIcon[device]
  return (
    <section className={styles.page}>
      <header className={styles.head}>
        <h1 className={styles.title}>{tw.title}</h1>
        <p className={styles.lead}>{tw.lead}</p>
        {info?.message && (
          <figure className={styles.word}>
            <figcaption>{tw.invitedBy}</figcaption>
            <blockquote>{info.message}</blockquote>
          </figure>
        )}
      </header>

      <div className={styles.steps}>
        <article className={styles.card}>
          <h2 className={styles.cardTitle}>
            <span className={styles.num}>1</span>
            {tw.speed.title}
          </h2>
          {speed.state === 'done' && (
            <div className={styles.result} data-verdict={verdictOf(speed.bps)} role="status">
              <Gauge size={20} aria-hidden="true" />
              <div>
                <p className={styles.verdict}>{tw.speed.verdict[verdictOf(speed.bps)]}</p>
                <p className={styles.quiet}>{tw.speed.result(formatBitrate(speed.bps), `${speed.rttMs} ms`)}</p>
              </div>
            </div>
          )}
          {speed.state === 'failed' && (
            <p className={styles.quiet} role="alert">
              {tw.speed.failed}
            </p>
          )}
          <Button variant={speed.state === 'done' ? 'secondary' : 'primary'} busy={speed.state === 'running'} onClick={measure} icon={<Gauge size={16} />}>
            {speed.state === 'running' ? tw.speed.running : speed.state === 'done' ? tw.speed.again : tw.speed.start}
          </Button>
          <p className={styles.fine}>{tw.speed.kept}</p>
        </article>

        <article className={styles.card}>
          <h2 className={styles.cardTitle}>
            <span className={styles.num}>2</span>
            {tw.devices.title}
          </h2>
          <div className={styles.devices} role="radiogroup" aria-label={tw.devices.label}>
            {DEVICES.map((d) => {
              const Icon = deviceIcon[d]
              return (
                <button key={d} type="button" role="radio" aria-checked={device === d} className={styles.device} onClick={() => setDevice(d)}>
                  <Icon size={20} aria-hidden="true" />
                  {tw.devices[d]}
                </button>
              )
            })}
          </div>

          <div className={styles.address}>
            <span className={styles.quiet}>{tw.address}</span>
            <code>{address}</code>
            <button type="button" className={styles.copy} onClick={copyAddress} aria-label={tw.copyAddress}>
              {copied ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
            </button>
          </div>

          <ol className={styles.guide} key={device}>
            {tw.guide[device].map((step, i) => (
              <li key={i}>
                <DevIcon size={14} aria-hidden="true" className={styles.stepIcon} />
                {step}
              </li>
            ))}
          </ol>

          <div className={styles.actions}>
            {device === 'tv' && (
              <>
                <a className={styles.download} href="/api/v1/clients/android-tv/apk" download>
                  <Download size={15} aria-hidden="true" />
                  {tw.downloadTv}
                </a>
                <Link className={styles.download} to="/appareil">
                  {tw.pair}
                </Link>
              </>
            )}
            {device === 'phone' && (
              <a className={styles.download} href="/api/v1/clients/android-mobile/apk" download>
                <Download size={15} aria-hidden="true" />
                {tw.downloadPhone}
              </a>
            )}
          </div>
        </article>
      </div>

      <Link to="/" className={styles.done}>
        {tw.done}
      </Link>
    </section>
  )
}
