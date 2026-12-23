import { Bookmark, ChevronRight, Hand, History, LogOut, Settings, SkipForward, SlidersHorizontal, Tv, User, Users } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import type { CSSProperties } from 'react'
import { useNavigate } from 'react-router-dom'
import { roleLabel, signOut, useCurrentMember } from '../../lib/household'
import { audioLabel, setPref, subtitleLabel, useMyList, usePrefs } from '../../lib/account'
import { useMe } from '../../lib/serverSession'
import { useActiveModules } from '../../lib/catalog'
import { t } from '../../i18n'
import styles from './UserMenu.module.css'
import { Switch } from '../../design/primitives/Switch'

/** count: a short figure on the right; detail: a second line under the label. */
type Entry = { icon: LucideIcon; label: string; count?: string; detail?: string; to: string }


/** Initial in the profile's colour: the same mark everywhere the profile appears. */
function Avatar({ name, hue, size }: { name: string; hue: string; size: number }) {
  return (
    <span
      className={styles.avatar}
      style={{ '--hue': hue, width: size, height: size, fontSize: size * 0.42 } as CSSProperties}
      aria-hidden="true"
    >
      {name[0]}
    </span>
  )
}

export function UserMenu({ close }: { close: () => void }) {
  const navigate = useNavigate()
  const prefs = usePrefs()
  const { count: listed } = useMyList()
  const me = useCurrentMember()
  const serverMe = useMe()
  const active = useActiveModules()
  // Switching keeps this account remembered on the device; signing out forgets it here.
  const leave = (forget: boolean) => {
    signOut(forget).then(() => go('/connexion'))
  }
  const entries: Entry[] = [
    { icon: User, label: t.shell.userMenu.account, to: '/compte' },
    // Signing a TV in from the phone or computer at hand: its code is typed here (/appareil).
    ...(serverMe ? [{ icon: Tv, label: t.shell.userMenu.connectTv, to: '/appareil' }] : []),
    { icon: Bookmark, label: t.shell.nav.myList, count: String(listed), to: '/ma-liste' },
    // i18n-ignore: module id
    ...(serverMe && active.has('requests') ? [{ icon: Hand, label: t.shell.nav.requests, to: '/demandes' }] : []),
    { icon: History, label: t.shell.nav.history, to: '/historique' },
    {
      icon: SlidersHorizontal,
      label: t.shell.userMenu.playback,
      detail: t.shell.userMenu.playbackDetail(prefs.audio === 'original' ? t.shell.userMenu.original : audioLabel(prefs.audio), subtitleLabel(prefs.subtitles)),
      to: '/compte#lecture',
    },
  ]

  const go = (to: string) => {
    navigate(to, { viewTransition: true })
    close()
  }

  // Cascade order: profiles, then entries, then the footer rows.
  const at = (i: number) => ({ '--i': i }) as CSSProperties
  const P = 0
  const E = entries.length

  return (
    <div className={styles.menu} style={{ '--hue': me.hue } as CSSProperties}>
      {/* The header takes the account's colour. */}
      <header className={styles.head} key={me.id}>
        <span className={styles.glow} aria-hidden="true" />
        <Avatar name={me.name} hue={me.hue} size={56} />
        <div className={styles.who}>
          <p className={styles.name}>{me.name}</p>
          <p className={styles.mail}>{me.email}</p>
          <p className={styles.role}>
            <span className={styles.roleChip}>{roleLabel[me.role]}</span>
            {me.role === 'child' && <span className={styles.roleNote}>{t.shell.userMenu.child}</span>}
          </p>
        </div>
      </header>


      <ul className={styles.list}>
        {entries.map(({ icon: Icon, label, count, detail, to }, i) => (
          <li key={label} style={at(P + i)} className={styles.li}>
            <button className={styles.entry} onClick={() => go(to)}>
              <span className={styles.iconBox}>
                <Icon size={16} strokeWidth={1.9} aria-hidden="true" />
              </span>
              <span className={styles.label}>
                {label}
                {detail && <span className={styles.detail}>{detail}</span>}
              </span>
              {count && <span className={styles.count}>{count}</span>}
              <ChevronRight size={16} className={styles.chev} aria-hidden="true" />
            </button>
          </li>
        ))}
        <li style={at(P + E)} className={styles.li}>
          <label className={styles.entry}>
            <span className={styles.iconBox}>
              <SkipForward size={16} strokeWidth={1.9} aria-hidden="true" />
            </span>
            <span className={styles.label}>
              {t.shell.userMenu.autoplay}
              <span className={styles.detail}>{prefs.autoplayNext ? t.shell.userMenu.autoplayOn : t.shell.userMenu.autoplayOff}</span>
            </span>
            <Switch checked={prefs.autoplayNext} onChange={(on) => setPref('autoplayNext', on)} hue="var(--tone)" />
          </label>
        </li>
      </ul>

      <ul className={`${styles.list} ${styles.foot}`}>
        {me.role === 'admin' && (
        <li style={at(P + E + 1)} className={styles.li}>
          <button className={styles.entry} onClick={() => go('/admin')}>
            <span className={styles.iconBox}>
              <Settings size={16} strokeWidth={1.9} aria-hidden="true" />
            </span>
            <span className={styles.label}>
              {t.shell.nav.admin}
              {serverMe?.admin_password_required && <span className={styles.detail}>{t.manage.adminUnlock.menu}</span>}
            </span>
            <ChevronRight size={16} className={styles.chev} aria-hidden="true" />
          </button>
        </li>
        )}
        <li style={at(P + E + 2)} className={styles.li}>
          <button className={styles.entry} onClick={() => leave(false)}>
            <span className={styles.iconBox}>
              <Users size={16} strokeWidth={1.9} aria-hidden="true" />
            </span>
            <span className={styles.label}>
              {t.shell.userMenu.switchAccount}
              <span className={styles.detail}>{t.shell.userMenu.switchHint}</span>
            </span>
            <ChevronRight size={16} className={styles.chev} aria-hidden="true" />
          </button>
        </li>
        <li style={at(P + E + 3)} className={styles.li}>
          <button className={`${styles.entry} ${styles.logout}`} onClick={() => leave(true)}>
            <span className={styles.iconBox}>
              <LogOut size={16} strokeWidth={1.9} aria-hidden="true" />
            </span>
            <span className={styles.label}>{t.shell.userMenu.signOut}</span>
          </button>
        </li>
      </ul>
    </div>
  )
}
