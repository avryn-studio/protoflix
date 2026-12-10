import { useState } from 'react'
import { errorText } from '../../api/errors'
import { deviceRefusalsApi, deviceRefusalsResource, transcodePlacementResource, type DeviceRefusals as Device } from '../../api/resources/admin'
import { invalidate, useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { formatRelative, t } from '../../i18n'
import { describeRefusal } from './refusalWords'
import styles from './LiveServerPage.module.css'
import own from './TranscodeChains.module.css'

/**
 * What each device took and never showed (ADR 0065), learnt from its players:
 * the administrator sees it and can make the server forget it.
 */
export function DeviceRefusals() {
  const view = useResource(deviceRefusalsResource)
  const chains = useResource(transcodePlacementResource).data?.chains
  const chainLabel = (n: string) => chains?.find((c) => c.name === n)?.label ?? n
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const tr = t.server.refusals
  const items = view.data?.items
  if (!items) return null

  const clear = (d: Device) => {
    setError('')
    setNote('')
    deviceRefusalsApi
      .clear(d.device_id)
      .then(() => {
        invalidate(deviceRefusalsResource)
        setNote(tr.cleared)
      })
      .catch((e) => setError(errorText(e, 'general')))
  }

  return (
    <section className={styles.section} aria-labelledby="device-refusals">
      <header className={styles.sectionHead}>
        <h2 id="device-refusals">{tr.title}</h2>
        <p>{tr.hint}</p>
      </header>
      {items.length === 0 ? (
        <p className={own.note}>{tr.none}</p>
      ) : (
        <ul className={own.chains}>
          {items.map((d) => (
            <li key={d.device_id} className={own.chain}>
              <strong>{d.device_name}</strong>
              <ul className={own.refusals}>
                {d.refusals.map((r) => (
                  <li key={`${r.chain}/${r.codec}/${r.bit_depth ?? 0}/${r.hdr ?? ''}`}>
                    {describeRefusal(r, chainLabel)}
                    <span className={own.note}>
                      {[r.decoder ? tr.decoder(r.decoder) : '', tr.seen(formatRelative(r.seen_at)), tr.times(r.times)].filter(Boolean).join(' · ')}
                    </span>
                  </li>
                ))}
              </ul>
              <Button variant="secondary" size="sm" aria-label={tr.clearLabel(d.device_name)} onClick={() => clear(d)}>
                {tr.clear}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {note && (
        <p className={own.note} role="status">
          {note}
        </p>
      )}
      {error && (
        <p className={own.note} role="alert">
          {error}
        </p>
      )}
    </section>
  )
}
