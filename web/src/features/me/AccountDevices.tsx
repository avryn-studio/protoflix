import { LogOut, Tv } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import { Skeleton } from '../../design/primitives/Skeleton'
import { t } from '../../i18n'
import { PhoneSignIn } from './PhoneSignIn'
import type { Device } from './accountDevicesList'
import { useSlidingRows } from './accountMotion'
import { Follow } from './accountParts'
import styles from './Account.module.css'

/** How many other devices show before « Show the others »: the recent ones say enough. */
const SHOWN = 6

type Props = {
  /** null while they are read. */
  devices: Device[] | null
  /** They could not be read. */
  failed: boolean
  /** A server signs in a TV or a phone; the demo does not. */
  server: boolean
  /** Reached for the phone's QR code (#telephone, from the administrator's first steps). */
  phone: boolean
  onReload: () => void
  /** Settles once the device is out, or refused. */
  onDisconnect: (ids: string[]) => Promise<unknown>
}

/** The devices signed in on this account: this one first, then the others; and how to add one. */
export function DevicesSection({ devices, failed, server, phone, onReload, onDisconnect }: Props) {
  const tp = t.account.page
  const [all, setAll] = useState(false)
  // Signing out every other device: said first, done on the second click.
  const [leaveAll, setLeaveAll] = useState(false)
  const [leaving, setLeaving] = useState<string[]>([])
  const rows = useSlidingRows<HTMLUListElement>()
  const phoneBox = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (phone) phoneBox.current?.scrollIntoView({ block: 'center' })
  }, [phone])

  const others = (devices ?? []).filter((d) => !d.current)
  // A button for one more row would take the row's place.
  const long = others.length > SHOWN + 1
  const listed = [...(devices ?? []).filter((d) => d.current), ...(all || !long ? others : others.slice(0, SHOWN))]
  const out = (ids: string[]) => {
    setLeaving((l) => [...l, ...ids])
    void onDisconnect(ids).finally(() => setLeaving((l) => l.filter((x) => !ids.includes(x))))
  }

  return (
    <>
      {/* Adding a device: a TV by its code, a phone by a QR code shown here. */}
      {server && (
        <div className={styles.connect}>
          <div className={styles.connectOne}>
            <span className={styles.entryIcon} aria-hidden="true">
              <Tv size={20} strokeWidth={1.7} />
            </span>
            <span className={styles.connectWords}>
              <strong>{tp.connectTv}</strong>
              {tp.connectTvHint}
            </span>
            <Link to="/appareil" className={buttonClass('secondary')}>
              {tp.connectTvAction}
            </Link>
          </div>
          <div id="telephone" ref={phoneBox} className={styles.connectOne} data-aimed={phone || undefined}>
            <Follow>
              <PhoneSignIn onUsed={onReload} />
            </Follow>
          </div>
        </div>
      )}

      {failed && !devices ? (
        <div className={styles.failed} role="alert">
          <p>{tp.devicesUnread}</p>
          <Button variant="secondary" size="sm" onClick={onReload}>
            {t.common.retry}
          </Button>
        </div>
      ) : !devices ? (
        <div className={styles.waiting} role="status" aria-label={t.common.loading}>
          <Skeleton height={56} count={3} />
        </div>
      ) : (
        <Follow>
          <ul className={styles.devices} ref={rows}>
            {listed.map((d) => (
              <li key={d.id} data-row={d.id} className={styles.device} data-current={d.current || undefined} data-leaving={leaving.includes(d.id) || undefined}>
                <span className={styles.entryIcon} data-on={d.current || undefined} aria-hidden="true">
                  <d.icon size={20} strokeWidth={1.7} />
                </span>
                <span className={styles.deviceWords}>
                  <span className={styles.label}>
                    {d.name}
                    {d.current && <span className={styles.here}>{tp.thisDevice}</span>}
                  </span>
                  <span className={styles.hint}>{d.detail}</span>
                </span>
                {!d.current && (
                  <Button variant="ghost" busy={leaving.includes(d.id)} icon={<LogOut size={16} aria-hidden="true" />} onClick={() => out([d.id])} aria-label={tp.disconnectOne(d.name)}>
                    <span className={styles.disconnectWord}>{tp.disconnect}</span>
                  </Button>
                )}
              </li>
            ))}
          </ul>
          {others.length === 0 && <p className={styles.alone}>{tp.alone}</p>}
          {others.length > 1 && (
            <div className={styles.deviceActions}>
              {long && (
                <Button variant="ghost" onClick={() => setAll((v) => !v)} aria-expanded={all}>
                  {all ? tp.fewerDevices : tp.moreDevices(others.length - SHOWN)}
                </Button>
              )}
              {leaveAll ? (
                <span className={styles.sure} role="group" aria-label={tp.disconnectOthers}>
                  <Button variant="ghost" onClick={() => setLeaveAll(false)} autoFocus>
                    {t.common.cancel}
                  </Button>
                  <Button
                    variant="danger"
                    icon={<LogOut size={16} aria-hidden="true" />}
                    onClick={() => {
                      setLeaveAll(false)
                      out(others.map((d) => d.id))
                    }}
                  >
                    {tp.disconnectOthersConfirm(others.length)}
                  </Button>
                </span>
              ) : (
                <Button variant="secondary" icon={<LogOut size={16} aria-hidden="true" />} onClick={() => setLeaveAll(true)}>
                  {tp.disconnectOthers}
                </Button>
              )}
            </div>
          )}
        </Follow>
      )}
    </>
  )
}
