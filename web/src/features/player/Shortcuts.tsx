import { X } from 'lucide-react'
import { useRef } from 'react'
import { useFocusTrap } from '../../design/primitives/focusTrap'
import styles from './Shortcuts.module.css'
import { t as dict } from '../../i18n'

/** The player's keys, as its keyboard handler reads them (PlayerPage). */
const groups = (): { title: string; keys: { keys: string[]; label: string }[] }[] => {
  const s = dict.player.shortcuts
  return [
    {
      title: s.groups.playback,
      keys: [
        { keys: [s.keys.space, 'K'], label: s.playPause },
        { keys: ['←', 'J'], label: s.back10 },
        { keys: ['→', 'L'], label: s.forward10 },
        { keys: ['N'], label: s.nextEpisode },
      ],
    },
    {
      title: s.groups.sound,
      keys: [
        { keys: ['↑', '↓'], label: s.volume },
        { keys: ['M'], label: s.mute },
        { keys: ['F'], label: s.fullscreen },
        { keys: ['C'], label: s.subtitles },
      ],
    },
    {
      title: s.groups.panels,
      keys: [
        { keys: ['I'], label: s.info },
        { keys: ['?'], label: s.help },
        { keys: [s.keys.escape], label: s.closePanel },
      ],
    },
  ]
}

/*
 * Drawn inside the player, not in a portal: in full screen only the player
 * is shown. Focus and Escape as in any dialog (useFocusTrap).
 */
export function Shortcuts({ onClose }: { onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  useFocusTrap(box, onClose)
  return (
    <div className={styles.scrim} onMouseDown={(e) => e.target === e.currentTarget && onClose()} onClick={(e) => e.stopPropagation()}>
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="shortcuts-title" tabIndex={-1} className={styles.box}>
        <header className={styles.head}>
          <h2 id="shortcuts-title" className={styles.title}>
            {dict.player.shortcuts.title}
          </h2>
          <button className={styles.close} onClick={onClose} aria-label={dict.common.close} data-autofocus>
            <X size={18} aria-hidden="true" />
          </button>
        </header>
        <div className={styles.groups}>
          {groups().map((g) => (
            <section key={g.title}>
              <h3 className={styles.group}>{g.title}</h3>
              <dl className={styles.list}>
                {g.keys.map((k) => (
                  <div key={k.label} className={styles.row}>
                    <dt className={styles.keys}>
                      {k.keys.map((key, i) => (
                        <span key={key}>
                          {i > 0 && <span className={styles.or}>{dict.player.shortcuts.or}</span>}
                          <kbd className={styles.kbd}>{key}</kbd>
                        </span>
                      ))}
                    </dt>
                    <dd className={styles.label}>{k.label}</dd>
                  </div>
                ))}
              </dl>
            </section>
          ))}
        </div>
      </div>
    </div>
  )
}
