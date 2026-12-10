import { ArrowDown, ArrowUp, X } from 'lucide-react'
import { Fragment, useState } from 'react'
import { Dialog } from '../../design/primitives/Dialog'
import { IconButton } from '../../design/primitives/IconButton'
import { Button } from '../../design/primitives/Button'
import { fmtTrack } from '../../lib/musicFormat'
import { formatText } from '../../lib/music'
import { usePlayer } from '../../lib/player'
import { useDeviceQueues } from '../../lib/useDeviceQueues'
import { toast } from '../../design/primitives/toast'
import type { QueueItem } from '../../lib/musicQueue'
import { t as dict } from '../../i18n'
import styles from './QueuePanel.module.css'

/*
 * The server's queue, seen and edited (ADR 0057, lot 3): what plays, then
 * what comes, in the order it will play (« À suivre », the album or
 * playlist, the radio, a heading where the part changes), each song with why
 * it is there. A coming song moves up or down
 * or leaves; what comes can be emptied.
 */

function Song({ it, now, first, last, part }: { it: QueueItem; now?: boolean; first?: boolean; last?: boolean; part?: string }) {
  const p = usePlayer()
  const tq = dict.player.queue
  // A cover the server has not (404): the plain ground, never a broken picture.
  const [noCover, setNoCover] = useState(false)
  return (
    <li className={styles.song} data-now={now || undefined}>
      {it.cover_url && !noCover ? (
        <img className={styles.cover} src={it.cover_url} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setNoCover(true)} />
      ) : (
        <span className={styles.cover} aria-hidden="true" />
      )}
      <span className={styles.text}>
        <span className={styles.title}>{it.title}</span>
        <span className={styles.meta}>{[it.artist, it.reason?.text].filter(Boolean).join(' · ')}</span>
        {/* What plays now, as the file is (lot 4): « FLAC · 24 bits · 96 kHz ». */}
        {now && it.format && <span className={styles.meta}>{formatText(it.format)}</span>}
        {part && <span className={styles.visuallyHidden}>{part}</span>}
      </span>
      {it.duration_ms ? <span className={`${styles.time} tabular`}>{fmtTrack(it.duration_ms / 1000)}</span> : null}
      {!now && (
        <span className={styles.tools}>
          {/* i18n-ignore: tooltip side */}
          <IconButton size="sm" label={tq.up(it.title)} tooltip="none" disabled={first} onClick={() => p.queueMove(it.id, -1)}>
            <ArrowUp size={15} aria-hidden="true" />
          </IconButton>
          {/* i18n-ignore: tooltip side */}
          <IconButton size="sm" label={tq.down(it.title)} tooltip="none" disabled={last} onClick={() => p.queueMove(it.id, 1)}>
            <ArrowDown size={15} aria-hidden="true" />
          </IconButton>
          {/* i18n-ignore: tooltip side */}
          <IconButton size="sm" label={tq.remove(it.title)} tooltip="none" onClick={() => p.queueRemove(it.id)}>
            <X size={15} aria-hidden="true" />
          </IconButton>
        </span>
      )}
    </li>
  )
}

/** The account's other devices with music (lot 5): resume theirs here, or send this one there. */
function Devices({ onClose }: { onClose: () => void }) {
  const p = usePlayer()
  const tq = dict.player.queue
  const others = useDeviceQueues(true).filter((x) => !x.this_device)
  if (others.length === 0) return null
  const go = (dir: 'from' | 'to', id: string, name: string) =>
    void p.transfer(dir, id).then(
      () => {
        if (dir === 'to') {
          toast(tq.sentTo(name))
          onClose()
        }
      },
      () => toast(tq.transferFailed),
    )
  return (
    <section aria-labelledby="queue-devices">
      <h3 id="queue-devices" className={styles.part}>
        {tq.devices}
      </h3>
      <ul className={styles.list}>
        {others.map((d) => {
          const name = d.device_name || tq.otherDevice
          return (
            <li key={d.device_id} className={styles.device}>
              <span className={styles.text}>
                <span className={styles.title}>{name}</span>
                <span className={styles.meta}>{d.current ? [d.current.title, d.current.artist].filter(Boolean).join(' · ') : tq.nothingThere}</span>
              </span>
              <span className={styles.deviceTools}>
                {d.current && !d.current.unavailable && (
                  <Button variant="secondary" size="sm" onClick={() => go('from', d.device_id, name)}>
                    {tq.resumeHere}
                  </Button>
                )}
                {p.queue && (
                  <Button variant="secondary" size="sm" onClick={() => go('to', d.device_id, name)}>
                    {tq.playThere}
                  </Button>
                )}
              </span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

export function QueuePanel({ onClose }: { onClose: () => void }) {
  const p = usePlayer()
  const q = p.queue
  const tq = dict.player.queue
  const coming = (q?.upcoming ?? []).filter((x) => !x.unavailable)
  const titles: Record<QueueItem['part'], string> = {
    next_up: tq.parts.next_up,
    context: q?.context.title ? tq.parts.contextOf(q.context.title) : tq.parts.context,
    auto: tq.parts.auto,
    offline: tq.parts.offline,
  }
  return (
    <Dialog labelledBy="queue-title" placement="side" onClose={onClose}>
      <div className={styles.panel}>
        <header className={styles.head}>
          <h2 id="queue-title" className={styles.h}>
            {tq.title}
          </h2>
          {/* i18n-ignore: tooltip side */}
          <IconButton size="sm" label={tq.close} tooltip="none" onClick={onClose}>
            <X size={16} aria-hidden="true" />
          </IconButton>
        </header>
        {!q ? (
          <p className={styles.empty}>{tq.none}</p>
        ) : (
          <>
            {q.current && (
              <section aria-labelledby="queue-now">
                <h3 id="queue-now" className={styles.part}>
                  {tq.now}
                </h3>
                <ol className={styles.list}>
                  <Song it={q.current} now />
                </ol>
              </section>
            )}
            {coming.length === 0 ? (
              <p className={styles.empty}>{q.settings.autoplay ? tq.endRadio : tq.end}</p>
            ) : (
              // One list, in the order the songs will play; a heading where the part changes.
              <section aria-labelledby="queue-coming">
                <h3 id="queue-coming" className={styles.visuallyHidden}>
                  {tq.coming}
                </h3>
                <ol className={styles.list}>
                  {coming.map((it, at) => (
                    <Fragment key={it.id}>
                      {(at === 0 || coming[at - 1].part !== it.part) && (
                        <li className={styles.part} aria-hidden="true">
                          {titles[it.part]}
                        </li>
                      )}
                      <Song it={it} first={at === 0} last={at === coming.length - 1} part={titles[it.part]} />
                    </Fragment>
                  ))}
                </ol>
              </section>
            )}
            <Devices onClose={onClose} />
            {coming.length > 0 && (
              <div className={styles.foot}>
                <Button variant="secondary" onClick={p.queueClear}>
                  {tq.clear}
                </Button>
              </div>
            )}
          </>
        )}
      </div>
    </Dialog>
  )
}
