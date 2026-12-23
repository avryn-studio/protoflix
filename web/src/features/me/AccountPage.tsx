import { Captions, Check, ChevronLeft, ChevronRight, FileArchive, KeyRound, MonitorSmartphone, Play } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { setPref, usePrefs } from '../../lib/account'
import type { Prefs } from '../../lib/account'
import { meApi } from '../../lib/accounts'
import type { ServerDevice } from '../../lib/accounts'
import { updateMember, useCurrentMember } from '../../lib/household'
import { saveAccountLocale } from '../../lib/languageSettings'
import { useSlidingIndicator } from '../../lib/motion'
import { usePhone } from '../../lib/phone'
import { usePlaybackPreferences } from '../../lib/playbackPrefs'
import { useMe } from '../../lib/serverSession'
import { languageName, t, useLocale } from '../../i18n'
import { AccountHero } from './AccountHero'
import { DevicesSection } from './AccountDevices'
import { demoDevices, fromDemo, fromServer } from './accountDevicesList'
import { PlaybackSection, SubtitlesSection } from './AccountPlayback'
import { SignInSection } from './AccountSignIn'
import { DataExport } from './DataExport'
import { TmdbCredit } from '../../components/ui/TmdbCredit'
import styles from './Account.module.css'

/** The sections, by their anchor: /compte#lecture is a link used elsewhere (account menu, first steps). */
const IDS = ['lecture', 'sous-titres', 'appareils', 'connexion', 'donnees'] as const
type Id = (typeof IDS)[number]
/** The phone's QR code, inside the devices. */
const PHONE = 'telephone' // i18n-ignore: anchor

const icons: Record<Id, LucideIcon> = { lecture: Play, 'sous-titres': Captions, appareils: MonitorSmartphone, connexion: KeyRound, donnees: FileArchive }

function sectionOf(hash: string, ids: readonly Id[]): Id | null {
  const anchor = hash.slice(1)
  return ids.find((id) => id === (anchor === PHONE ? 'appareils' : anchor)) ?? null
}

/**
 * « Mon compte »: the person at the top, lit by their colour; then the sections, whose list
 * says how each one stands before it is opened, and one section at a time beside it. On a
 * phone the list is the page, and a section opens over it.
 */
export function AccountPage() {
  const p = usePrefs()
  const locale = useLocale()
  const me = useCurrentMember()
  const serverMe = useMe()
  const server = serverMe !== null
  const playback = usePlaybackPreferences()
  const phone = usePhone()
  const { hash, state } = useLocation()
  const navigate = useNavigate()
  const tp = t.account.page

  /* ---------- Saving: every change at once, confirmed in one place ---------- */
  const [saved, setSaved] = useState(0)
  const [error, setError] = useState('')
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  const confirm = () => {
    setSaved((n) => n + 1)
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setSaved(0), 1900)
  }
  const save = <K extends keyof Prefs>(k: K, v: Prefs[K]) => {
    setPref(k, v)
    confirm()
  }
  /** On a server each change is a request: confirmed once it is kept, or what went wrong. */
  const done = (request: Promise<unknown>) => {
    setError('')
    return request.then(confirm, (e) => setError(errorText(e, 'accounts')))
  }

  /* ---------- Who ---------- */
  // The colour shows as soon as it is chosen; the server's answer follows.
  const [hueAsked, setHueAsked] = useState<string | null>(null)
  const hue = hueAsked ?? me.hue
  const saveName = (name: string) => {
    if (server) return void done(meApi.update({ display_name: name }))
    updateMember(me.id, { name })
    confirm()
  }
  const saveHue = (h: string) => {
    if (h === hue) return
    if (!server) {
      updateMember(me.id, { hue: h })
      return confirm()
    }
    setHueAsked(h)
    void done(meApi.update({ color: h })).finally(() => setHueAsked((x) => (x === h ? null : x)))
  }
  const saveQuickCode = (code: string | null) => {
    if (server) return void done(code === null ? meApi.clearQuickCode() : meApi.setQuickCode(code))
    updateMember(me.id, { pin: code !== null })
    confirm()
  }

  /* ---------- Devices ---------- */
  const [demo, setDemo] = useState(demoDevices)
  const [read, setRead] = useState<ServerDevice[] | null>(null)
  const [unread, setUnread] = useState(false)
  const loadDevices = useCallback(() => {
    return meApi.devices().then(
      (list) => {
        setRead(list)
        setUnread(false)
      },
      () => setUnread(true),
    )
  }, [])
  useEffect(() => {
    if (server) void loadDevices()
  }, [server, loadDevices])
  // Said at render, so the text follows the language shown.
  const devices = server ? (read?.map(fromServer) ?? null) : demo.map(fromDemo)
  const disconnect = (ids: string[]): Promise<unknown> => {
    if (!server) {
      setDemo((l) => l.filter((x) => !ids.includes(x)))
      return Promise.resolve()
    }
    // Whatever was refused, the list says who is still in.
    return done(Promise.all(ids.map((id) => meApi.revokeDevice(id)))).then(loadDevices)
  }

  /* ---------- The sections and how each stands ---------- */
  const ids: readonly Id[] = server ? IDS : IDS.filter((id) => id !== 'donnees')
  const named = (langs: string[]) => langs.slice(0, 2).map((l) => languageName(l)).join(', ')
  const mode = playback?.subtitle_mode
  const stands: Record<Id, string> = {
    lecture: server ? (playback ? named(playback.audio_languages) || t.account.prefs.audio.original : '') : t.account.prefs.audio[p.audio],
    'sous-titres': server
      ? [mode && t.account.languages.modes[mode]?.label, mode === 'always' || mode === 'hearing_impaired' ? named(playback!.subtitle_languages) : ''].filter(Boolean).join(' · ')
      : t.account.prefs.subtitles[p.subtitles],
    appareils: devices ? tp.connected(devices.length) : '',
    connexion: serverMe?.second_factor === undefined ? me.email : tp.secondFactorIs(serverMe.second_factor),
    donnees: tp.dataStands,
  }
  const names: Record<Id, string> = { lecture: tp.parts.playback, 'sous-titres': tp.parts.subtitles, appareils: tp.parts.devices, connexion: tp.parts.signIn, donnees: tp.parts.data }
  const heads: Record<Id, { title: string; hint?: string }> = {
    lecture: { title: tp.playback, hint: tp.playbackHint },
    'sous-titres': { title: tp.subtitles, hint: tp.subHint },
    appareils: { title: tp.devices, hint: tp.devicesHint },
    connexion: { title: tp.signIn, hint: tp.signInHint },
    donnees: { title: t.account.dataExport.title },
  }

  /* ---------- Which one is open ---------- */
  const asked = sectionOf(hash, ids)
  // Beside the list there is always one; on a phone, none means the list itself.
  const open = asked ?? (phone ? null : ids[0])
  // A section once opened stays drawn: a password half typed, or the recovery codes shown once, survive a look elsewhere.
  const [seen, setSeen] = useState<{ open: Id | null; from: 'next' | 'prev' | null; visited: Id[] }>({ open, from: null, visited: open ? [open] : [] })
  if (seen.open !== open) {
    const later = open !== null && (seen.open === null || ids.indexOf(open) > ids.indexOf(seen.open))
    setSeen({ open, from: later ? 'next' : 'prev', visited: open && !seen.visited.includes(open) ? [...seen.visited, open] : seen.visited })
  }

  const shell = useRef<HTMLDivElement>(null)
  const list = useRef<HTMLElement>(null)
  const mark = useSlidingIndicator(list, '[aria-current="true"]', `${open}`)
  const last = useRef({ open, phone })
  useLayoutEffect(() => {
    const { open: was, phone: wasPhone } = last.current
    last.current = { open, phone }
    // A window resized, a phone turned: nobody asked to move.
    if (was === open || wasPhone !== phone) return
    if (phone) {
      window.scrollTo({ top: 0 })
      // The screen changed: a screen reader and the keyboard follow it, in and back out.
      const next = open ? document.getElementById(`${open}-title`) : list.current?.querySelector<HTMLElement>(`[data-id="${was}"]`)
      next?.focus({ preventScroll: true })
      return
    }
    // Read from its start, when the previous one had been scrolled past.
    const top = shell.current?.getBoundingClientRect().top ?? 0
    if (top < 0) window.scrollBy({ top: top - 96 })
  }, [open, phone])

  const sections: Record<Id, () => ReactNode> = {
    lecture: () => <PlaybackSection p={p} save={save} accountId={serverMe?.id ?? ''} done={done} />,
    'sous-titres': () => <SubtitlesSection p={p} save={save} accountId={serverMe?.id ?? ''} done={done} />,
    appareils: () => <DevicesSection devices={devices} failed={unread} server={server} phone={hash === `#${PHONE}`} onReload={loadDevices} onDisconnect={disconnect} />,
    connexion: () => (
      <SignInSection
        me={me}
        server={server}
        secondFactor={serverMe?.second_factor}
        onQuickCode={saveQuickCode}
        onPasswordChanged={() => {
          confirm()
          void loadDevices()
        }}
      />
    ),
    donnees: () => <DataExport />,
  }

  return (
    <div className={styles.page} style={{ '--hue': hue } as CSSProperties} data-open={phone && open ? '' : undefined}>
      <AccountHero me={me} hue={hue} locale={locale} maxName={server ? 64 : 24} onName={saveName} onHue={saveHue} onLocale={(v) => (server ? void done(saveAccountLocale(v)) : save('language', v))} />

      <div className={styles.shell} ref={shell}>
        <nav className={styles.contents} aria-label={tp.contents} ref={list}>
          <span className={styles.mark} style={mark} aria-hidden="true" />
          <ul>
            {ids.map((id, i) => {
              const Icon = icons[id]
              return (
                <li key={id} style={{ '--i': i } as CSSProperties}>
                  {/* On a phone each section is a step the « back » gesture undoes. */}
                  <Link className={styles.stop} to={`#${id}`} replace={!phone} state={phone ? { fromList: true } : undefined} data-id={id} aria-current={id === open ? 'true' : undefined}>
                    <Icon size={20} strokeWidth={1.8} aria-hidden="true" />
                    <span className={styles.contentsWords}>
                      <span>{names[id]}</span>
                      <span className={styles.stands}>{stands[id]}</span>
                    </span>
                    <ChevronRight size={18} className={styles.go} aria-hidden="true" />
                  </Link>
                </li>
              )
            })}
          </ul>
        </nav>

        <div className={styles.panel}>
          {ids
            .filter((id) => seen.visited.includes(id) || id === open)
            .map((id) => (
              <section key={id} id={id} className={styles.section} data-active={id === open || undefined} data-from={id === open ? (seen.from ?? undefined) : undefined} aria-labelledby={`${id}-title`}>
                {phone && (
                  <button type="button" className={styles.back} onClick={() => ((state as { fromList?: boolean } | null)?.fromList ? navigate(-1) : navigate('/compte', { replace: true }))}>
                    <ChevronLeft size={20} aria-hidden="true" />
                    {tp.title}
                  </button>
                )}
                <header className={styles.sectionHead}>
                  <h2 id={`${id}-title`} tabIndex={-1}>
                    {heads[id].title}
                  </h2>
                  {heads[id].hint && <p>{heads[id].hint}</p>}
                </header>
                {sections[id]()}
              </section>
            ))}
        </div>
      </div>

      <div className={styles.credits}>
        <TmdbCredit />
      </div>

      {/* Every change saves at once: confirmed here, in sight wherever the page is scrolled. */}
      <div className={styles.status}>
        <span role="status">
          {saved > 0 && !error && (
            <span className={styles.saved} key={saved}>
              <Check size={16} strokeWidth={3} aria-hidden="true" />
              {tp.saved}
            </span>
          )}
        </span>
        {error && (
          <span className={styles.statusError} role="alert">
            {error}
          </span>
        )}
      </div>
    </div>
  )
}
