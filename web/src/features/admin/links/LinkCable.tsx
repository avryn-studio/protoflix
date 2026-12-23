import { Server } from 'lucide-react'
import { serverInfoResource } from '../../../api/resources/admin'
import { useResource } from '../../../api/store'
import { t } from '../../../i18n'
import type { LinkHealth } from './linkData'
import styles from './Links.module.css'

/** This server, the other one, and the cable between them: whole when they talk, cut when they no longer do. */
export function LinkCable({ peer, health, busy, large }: { peer: string; health: LinkHealth; busy?: boolean; large?: boolean }) {
  const here = useResource(serverInfoResource).data?.name || t.server.area.linkPage.here
  return (
    <span className={styles.cable} data-health={health} data-large={large || undefined}>
      <span className={styles.end} data-here="">
        <Server size={large ? 22 : 17} strokeWidth={1.7} aria-hidden="true" />
        <span>{here}</span>
      </span>
      <svg className={styles.wire} viewBox="0 0 100 8" preserveAspectRatio="none" aria-hidden="true">
        <path d="M0 4H100" className={styles.line} />
        {busy && <path d="M0 4H100" className={styles.flow} />}
      </svg>
      <span className={styles.end}>
        <Server size={large ? 22 : 17} strokeWidth={1.7} aria-hidden="true" />
        <b>{peer}</b>
      </span>
    </span>
  )
}
