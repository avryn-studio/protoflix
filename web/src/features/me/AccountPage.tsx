import { Check, KeyRound, Laptop, LogOut, Monitor, Smartphone, Tablet, Tv } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Artwork } from '../../components/Artwork'
import { artFor } from '../../lib/library'
import { audioLabel, setPref, subtitleLabel, usePrefs } from '../../lib/account'
import { ago, meApi } from '../../lib/accounts'
import type { ServerDevice } from '../../lib/accounts'
import { hues, roleLabel, updateMember, useCurrentMember } from '../../lib/household'
import { useMe } from '../../lib/serverSession'
import { usePlaybackPreferences } from '../../lib/playbackPrefs'
import { LanguagePrefs } from './LanguagePrefs'
import { PhoneSignIn } from './PhoneSignIn'
import { SecondFactorSettings } from './SecondFactor'
import { DataExport } from './DataExport'
import type { Prefs } from '../../lib/account'
import { Segmented } from '../admin/ui'
import styles from './Me.module.css'
import { errorText } from '../../api/errors'
import { Switch } from '../../design/primitives/Switch'
import { buttonClass } from '../../design/primitives/buttonClass'
import { formatBitrate, LOCALES, localeNames, t, useLocale } from '../../i18n'
import { saveAccountLocale } from '../../lib/languageSettings'

/** The choices of quality away from home, read in the language shown. */
const qualityLabel = (): Record<Prefs['remoteQuality'], string> => ({
  original: t.account.page.qualityOriginal,
  '1080-20': `1080p · ${formatBitrate(20_000_000)}`,
  '1080-8': `1080p · ${formatBitrate(8_000_000)}`,
  '720-4': `720p · ${formatBitrate(4_000_000)}`,
})

type Device = { id: string; name: string; detail: string; icon: LucideIcon; current?: boolean }
type DemoId = keyof typeof t.account.devices.demo
const demoIcons: Record<DemoId, LucideIcon> = { d1: Laptop, d2: Tv, d3: Tablet, d4: Monitor }
const initialDevices = Object.keys(demoIcons) as DemoId[]

/** A demo device, in the language shown. */
function fromDemo(id: DemoId): Device {
  return { id, ...t.account.devices.demo[id], icon: demoIcons[id], current: id === 'd1' }
}

/** A server device, said the way the screen shows devices: its kind in words, not the client's id. */
function fromServer(d: ServerDevice): Device {
  const td = t.account.devices
  const client = d.client.toLowerCase()
  const tv = client.includes('tv')
  const mobile = !tv && (client.includes('android') || client.includes('ios') || client.includes('mobile'))
  const web = !tv && !mobile && client.includes('web')
  const icon = tv ? Tv : mobile ? Smartphone : web ? Laptop : Monitor
  const kind = tv ? td.kinds.tv : mobile ? td.kinds.mobile : web ? td.kinds.web : d.client
  const where = d.network === 'remote' ? td.remote : td.home
  return { id: d.id, name: d.current ? td.thisBrowser : d.name, detail: `${d.current ? d.name : kind} · ${where} · ${d.current ? td.activeNow : ago(d.last_seen_at)}`, icon, current: d.current }
}

/** How many devices show before « Show the others »: the recent ones say enough. */
const DEVICES_SHOWN = 6

/** Changing the password: current one, new one, and the server's verdict. */
function PasswordChange({ onDone }: { onDone: () => void }) {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <form
      className={styles.passwordForm}
      onSubmit={(e) => {
        e.preventDefault()
        if (!current || next.length < 8) return
        setBusy(true)
        setError('')
        meApi
          .password(current, next)
          .then(onDone)
          .catch((err) => setError(errorText(err, 'accounts')))
          .finally(() => setBusy(false))
      }}
    >
      <input type="password" className={styles.textInput} autoComplete="current-password" placeholder={t.account.password.current} value={current} onChange={(e) => setCurrent(e.target.value)} autoFocus aria-label={t.account.password.current} />
      <input type="password" className={styles.textInput} autoComplete="new-password" placeholder={t.account.password.newPlaceholder} value={next} onChange={(e) => setNext(e.target.value)} aria-label={t.account.password.new} />
      <button type="submit" className={styles.pill} disabled={busy || !current || next.length < 8}>
        {busy ? t.common.saving : t.common.save}
      </button>
      {error && (
        <p className={styles.formError} role="alert">
          {error}
        </p>
      )}
    </form>
  )
}

/** A part of the page: its title, then its settings in one grouped list. */
function Section({ title, hint, children, id }: { title: string; hint?: string; children: ReactNode; id: string }) {
  // Reached by its anchor (/compte#lecture, from the account menu): brought into view once drawn.
  const here = useRef<HTMLElement>(null)
  useEffect(() => {
    const el = here.current
    if (!el || window.location.hash !== `#${id}`) return
    const go = () => el.scrollIntoView({ block: 'start' })
    go()
    // The sections above may still be filling in: kept in view while the page settles, unless the person scrolls.
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(go)
    ro.observe(document.body)
    const stop = () => ro.disconnect()
    const timer = window.setTimeout(stop, 1500)
    const by = ['wheel', 'touchstart', 'keydown'] as const
    by.forEach((e) => window.addEventListener(e, stop, { once: true, passive: true }))
    return () => {
      stop()
      window.clearTimeout(timer)
      by.forEach((e) => window.removeEventListener(e, stop))
    }
  }, [id])
  return (
    <section ref={here} id={id} className={styles.section} aria-labelledby={`${id}-title`}>
      <header className={styles.sectionHead}>
        <h2 id={`${id}-title`}>{title}</h2>
        {hint && <p>{hint}</p>}
      </header>
      <div className={styles.group}>{children}</div>
    </section>
  )
}

/**
 * One setting: its words on the left, its control on the right. A control that needs the width
 * (a choice among several, a list) goes under its words on a narrow screen; a switch or a button
 * (`inline`) stays beside them.
 */
function Field({ label, hint, children, inline }: { label: string; hint?: string; children?: ReactNode; inline?: boolean }) {
  return (
    <div className={styles.field} data-inline={inline ? '' : undefined}>
      <div className={styles.fieldText}>
        <span className={styles.fieldLabel}>{label}</span>
        {hint && <span className={styles.fieldHint}>{hint}</span>}
      </div>
      {children && <div className={styles.fieldControl}>{children}</div>}
    </div>
  )
}

/**
 * Quick code for this device: "Définir" when none, "Modifier" / "Retirer" when set,
 * greyed out when the admin hasn't allowed it (GET /me: has_quick_code, policy.quick_code_allowed).
 */
function QuickCode({ allowed, has, onSave, onRemove }: { allowed: boolean; has: boolean; onSave: (code: string) => void; onRemove: () => void }) {
  const [editing, setEditing] = useState(false)
  const [code, setCode] = useState('')
  if (!allowed) {
    return (
      <button className={styles.ghost} disabled>
        {t.account.quickCode.notAllowed}
      </button>
    )
  }
  if (editing) {
    return (
      <form
        className={styles.codeForm}
        onSubmit={(e) => {
          e.preventDefault()
          if (code.length !== 4) return
          onSave(code)
          setEditing(false)
          setCode('')
        }}
      >
        <input
          className={styles.codeInput}
          inputMode="numeric"
          autoFocus
          maxLength={4}
          value={code}
          onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 4))}
          aria-label={t.account.quickCode.newCode}
          placeholder="••••"
        />
        <button type="submit" className={styles.pill} disabled={code.length !== 4}>
          {t.common.save}
        </button>
        <button type="button" className={styles.ghost} onClick={() => setEditing(false)}>
          {t.common.cancel}
        </button>
      </form>
    )
  }
  return (
    <div className={styles.codeForm}>
      {has && (
        <button className={styles.ghost} onClick={onRemove}>
          {t.common.remove}
        </button>
      )}
      <button className={styles.ghost} onClick={() => setEditing(true)}>
        <KeyRound size={14} aria-hidden="true" />
        {has ? t.common.edit : t.account.quickCode.set}
      </button>
    </div>
  )
}

/** The page's parts, in order, for the table of contents. */
type Part = { id: string; label: string }

/**
 * The table of contents: a column beside the settings on a computer, a row of chips that scrolls
 * sideways on a phone. The part in view is marked as the page scrolls.
 */
function Contents({ parts }: { parts: Part[] }) {
  const [current, setCurrent] = useState(parts[0]?.id ?? '')
  const ids = parts.map((p) => p.id).join(' ')
  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return
    // The part whose top crossed the upper third of the screen is the one being read.
    const io = new IntersectionObserver(
      (entries) => {
        const seen = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
        if (seen) setCurrent(seen.target.id)
      },
      { rootMargin: '-25% 0px -65% 0px' },
    )
    ids.split(' ').forEach((id) => {
      const el = document.getElementById(id)
      if (el) io.observe(el)
    })
    return () => io.disconnect()
  }, [ids])
  // On a phone, the chip of the part in view stays in sight in its row.
  const row = useRef<HTMLUListElement>(null)
  useEffect(() => {
    const el = row.current?.querySelector<HTMLElement>('[aria-current="true"]')
    const list = row.current
    if (el && list && list.scrollWidth > list.clientWidth) list.scrollTo({ left: el.offsetLeft - list.clientWidth / 2 + el.offsetWidth / 2, behavior: 'smooth' })
  }, [current])
  return (
    <nav className={styles.contents} aria-label={t.account.page.contents}>
      <ul ref={row}>
        {parts.map((p) => (
          <li key={p.id}>
            <a
              href={`#${p.id}`}
              aria-current={p.id === current ? 'true' : undefined}
              onClick={(e) => {
                e.preventDefault()
                document.getElementById(p.id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
                window.history.replaceState(window.history.state, '', `#${p.id}`)
                setCurrent(p.id)
              }}
            >
              {p.label}
            </a>
          </li>
        ))}
      </ul>
    </nav>
  )
}

const PHONE_ANCHOR = 'telephone' // i18n-ignore: anchor

export function AccountPage() {
  const p = usePrefs()
  const locale = useLocale()
  const me = useCurrentMember()
  const serverMe = useMe()
  const server = serverMe !== null
  const serverId = useMe()?.id ?? ''
  // Reached from the administrator's first steps (#telephone): the phone's QR code in view.
  const phoneBox = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (server && window.location.hash === `#${PHONE_ANCHOR}`) phoneBox.current?.scrollIntoView({ block: 'center' })
  }, [server])
  const playback = usePlaybackPreferences()
  const [demoDevices, setDemoDevices] = useState<string[]>(initialDevices)
  const [serverDevices, setServerDevices] = useState<ServerDevice[] | null>(null)
  const [allDevices, setAllDevices] = useState(false)
  // Signing out every other device: said first, done on the second click.
  const [leaveAll, setLeaveAll] = useState(false)
  // Said at render, so the text follows the language shown.
  const devices = server ? (serverDevices ?? []).map(fromServer) : initialDevices.filter((id) => demoDevices.includes(id)).map(fromDemo)
  const [saved, setSaved] = useState(0)
  const [error, setError] = useState('')
  const [changingPassword, setChangingPassword] = useState(false)
  const [passwordChanged, setPasswordChanged] = useState(false)
  // The name is typed here and saved when the field is left (one request, not one per key).
  const [name, setName] = useState<string | null>(null)
  const timer = useRef(0)

  const loadDevices = useCallback(() => {
    meApi
      .devices()
      .then((list) => setServerDevices(list))
      .catch((e) => setError(errorText(e, 'accounts')))
  }, [])
  useEffect(() => {
    if (server) loadDevices()
  }, [server, loadDevices])

  // Every change saves at once; a small mark confirms it.
  const confirm = () => {
    setSaved((n) => n + 1)
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setSaved(0), 1800)
  }
  const save = <K extends keyof Prefs>(k: K, v: Prefs[K]) => {
    setPref(k, v)
    confirm()
  }
  // On a server, each change is a request; the screen confirms once it is saved.
  const done = (p: Promise<unknown>) => {
    setError('')
    p.then(confirm).catch((e) => setError(errorText(e, 'accounts')))
  }
  const saveProfile = (patch: { name?: string; hue?: string }) => {
    if (!server) {
      updateMember(me.id, patch)
      return confirm()
    }
    done(meApi.update({ ...(patch.name !== undefined ? { display_name: patch.name } : {}), ...(patch.hue ? { color: patch.hue } : {}) }))
  }
  const saveQuickCode = (code: string | null) => {
    if (!server) {
      updateMember(me.id, { pin: code !== null })
      return confirm()
    }
    done(code === null ? meApi.clearQuickCode() : meApi.setQuickCode(code))
  }
  const disconnect = (id: string) => {
    if (!server) return setDemoDevices((l) => l.filter((x) => x !== id))
    done(meApi.revokeDevice(id).then(loadDevices))
  }
  const others = devices.filter((d) => !d.current)
  const disconnectOthers = () => {
    setLeaveAll(false)
    if (!server) return setDemoDevices((l) => l.filter((x) => devices.find((d) => d.id === x)?.current))
    done(Promise.all(others.map((d) => meApi.revokeDevice(d.id))).then(loadDevices))
  }
  const listed = allDevices ? devices : devices.slice(0, DEVICES_SHOWN)
  const shownName = name ?? me.name

  const tp = t.account.page
  const parts: Part[] = [
    { id: 'profil', label: tp.parts.profile },
    { id: 'lecture', label: tp.parts.playback },
    { id: 'sous-titres', label: tp.parts.subtitles },
    { id: 'connexion', label: tp.parts.signIn },
    { id: 'appareils', label: tp.parts.devices },
    ...(server ? [{ id: 'donnees', label: tp.parts.data }] : []),
  ]

  return (
    <div className={styles.page} style={{ '--hue': me.hue } as CSSProperties}>
      <div className={styles.account}>
        <header className={styles.accountHead}>
          <h1 className={styles.title}>{tp.title}</h1>
          <p className={styles.sub}>{tp.sub}</p>
        </header>

        <Contents parts={parts} />

        <div className={styles.sections}>
          {/* ---------- Profile ---------- */}
          <Section id="profil" title={tp.parts.profile}>
            <div className={styles.identity}>
              <span className={styles.avatar} aria-hidden="true" key={me.hue + shownName[0]}>
                {shownName.trim()[0] ?? '?'}
              </span>
              <label className={styles.nameField}>
                <span className={styles.fieldLabel}>{tp.displayName}</span>
                <input
                  value={shownName}
                  maxLength={server ? 64 : 24}
                  onChange={(e) => (server ? setName(e.target.value) : saveProfile({ name: e.target.value }))}
                  onBlur={() => {
                    if (name !== null && name.trim() && name.trim() !== me.name) saveProfile({ name: name.trim() })
                    setName(null)
                  }}
                  onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
                  className={styles.nameInput}
                />
                <span className={styles.fieldHint}>
                  <span className={styles.roleChip}>{roleLabel[me.role]}</span>
                  {me.role === 'admin' ? tp.roleAdmin : me.role === 'child' ? tp.roleChild : tp.roleAdult}
                </span>
              </label>
            </div>
            <Field label={tp.profileColor}>
              <div className={styles.hues} role="radiogroup" aria-label={tp.profileColor}>
                {hues.map((h) => (
                  <button
                    key={h}
                    role="radio"
                    aria-checked={me.hue === h}
                    aria-label={t.auth.color(h)}
                    className={styles.hue}
                    style={{ '--c': h } as CSSProperties}
                    onClick={() => saveProfile({ hue: h })}
                  >
                    <Check size={14} strokeWidth={3} aria-hidden="true" />
                  </button>
                ))}
              </div>
            </Field>
          </Section>

          {/* ---------- Playback ---------- */}
          <Section id="lecture" title={tp.playback} hint={tp.playbackHint}>
            <Field label={tp.language} hint={tp.languageHint}>
              <Segmented
                label={tp.language}
                value={locale}
                onChange={(v) => (server ? done(saveAccountLocale(v)) : save('language', v))}
                options={LOCALES.map((id) => ({ id, label: localeNames[id], lang: id }))}
              />
            </Field>
            {/* On a server, the account's languages (any, in order); the demo keeps its browser choices. */}
            {playback && serverId ? (
              <LanguagePrefs accountId={serverId} prefs={playback} />
            ) : (
              <>
                <Field label={tp.audio} hint={audioLabel(p.audio)}>
                  <Segmented
                    label={tp.audio}
                    value={p.audio}
                    onChange={(v) => save('audio', v)}
                    options={[
                      { id: 'original', label: tp.audioOriginal },
                      { id: 'fr', label: tp.french },
                      { id: 'en', label: tp.english },
                    ]}
                  />
                </Field>
                <Field label={tp.subtitles} hint={subtitleLabel(p.subtitles)}>
                  <Segmented
                    label={tp.subtitles}
                    value={p.subtitles}
                    onChange={(v) => save('subtitles', v)}
                    options={[
                      { id: 'auto', label: tp.subtitlesAuto },
                      { id: 'fr', label: tp.french },
                      { id: 'en', label: tp.english },
                      { id: 'off', label: t.common.none },
                    ]}
                  />
                </Field>
              </>
            )}
            <Field label={tp.remoteQuality} hint={tp.remoteQualityHint}>
              <select className={styles.select} aria-label={tp.remoteQuality} value={p.remoteQuality} onChange={(e) => save('remoteQuality', e.target.value as Prefs['remoteQuality'])}>
                {Object.entries(qualityLabel()).map(([k, v]) => (
                  <option key={k} value={k}>
                    {v}
                  </option>
                ))}
              </select>
            </Field>
            <Field inline label={tp.autoplay} hint={tp.autoplayHint}>
              <Switch hue="var(--hue)" label={tp.autoplay} checked={p.autoplayNext} onChange={(v) => save('autoplayNext', v)} />
            </Field>
            <Field inline label={tp.skipIntro} hint={tp.skipIntroHint}>
              <Switch hue="var(--hue)" label={tp.skipIntro} checked={p.skipIntro} onChange={(v) => save('skipIntro', v)} />
            </Field>
            <Field label={tp.trailers} hint={tp.trailersHint}>
              <Segmented
                label={tp.trailers}
                value={p.trailers}
                onChange={(v) => save('trailers', v)}
                options={[
                  { id: 'ask', label: tp.trailersAsk },
                  { id: 'allow', label: tp.trailersAllow },
                ]}
              />
            </Field>
            <Field inline label={tp.heroTrailer} hint={tp.heroTrailerHint}>
              <Switch hue="var(--hue)" label={tp.heroTrailer} checked={p.heroTrailer} onChange={(v) => save('heroTrailer', v)} />
            </Field>
          </Section>

          {/* ---------- Subtitles look ---------- */}
          <Section id="sous-titres" title={tp.subLook} hint={tp.subLookHint}>
            <div className={styles.subDemo}>
              <Artwork spec={artFor('subtitle-preview')} className={styles.fill} />
              <span className={styles.subLine} data-size={p.subSize} data-bg={p.subBackground || undefined}>
                {tp.subSample}
              </span>
            </div>
            <Field label={tp.size}>
              <Segmented
                label={tp.size}
                value={p.subSize}
                onChange={(v) => save('subSize', v)}
                options={[
                  { id: 's', label: tp.sizes.s },
                  { id: 'm', label: tp.sizes.m },
                  { id: 'l', label: tp.sizes.l },
                ]}
              />
            </Field>
            <Field inline label={tp.subBackground} hint={tp.subBackgroundHint}>
              <Switch hue="var(--hue)" label={tp.subBackground} checked={p.subBackground} onChange={(v) => save('subBackground', v)} />
            </Field>
          </Section>

          {/* ---------- Sign-in ---------- */}
          <Section id="connexion" title={tp.signIn} hint={tp.signInHint}>
            <Field inline label={t.auth.email} hint={me.email}>
              {!server && <button className={styles.ghost}>{t.common.edit}</button>}
            </Field>
            <Field inline label={t.auth.password} hint={passwordChanged ? tp.passwordChanged : server ? tp.passwordRule : tp.passwordDemoAge}>
              {!changingPassword && (
                <button className={styles.ghost} onClick={() => setChangingPassword(true)}>
                  <KeyRound size={14} aria-hidden="true" />
                  {tp.change}
                </button>
              )}
            </Field>
            {changingPassword &&
              (server ? (
                <PasswordChange
                  onDone={() => {
                    setChangingPassword(false)
                    setPasswordChanged(true)
                    confirm()
                    loadDevices()
                  }}
                />
              ) : (
                <p className={styles.fieldHint}>{tp.passwordDemo}</p>
              ))}
            <Field inline label={tp.quickCode} hint={me.quickCodeAllowed ? tp.quickCodeHint : tp.quickCodeOff}>
              <QuickCode allowed={me.quickCodeAllowed} has={me.pin} onSave={(code) => saveQuickCode(code)} onRemove={() => saveQuickCode(null)} />
            </Field>
            {/* A server that knows the double authentication says whether it is on (ADR 0060). */}
            {serverMe?.second_factor !== undefined && (
              <div className={styles.fieldBlock}>
                <div className={styles.fieldText}>
                  <span className={styles.fieldLabel}>{t.account.secondFactor.title}</span>
                  <span className={styles.fieldHint}>{t.account.secondFactor.hint}</span>
                </div>
                <SecondFactorSettings on={serverMe.second_factor} />
              </div>
            )}
          </Section>

          {/* ---------- Devices ---------- */}
          <Section id="appareils" title={tp.devices} hint={tp.devicesHint}>
            <ul className={styles.devices}>
              {listed.map((d) => (
                <li key={d.id} className={styles.device}>
                  <span className={styles.deviceIcon} aria-hidden="true">
                    <d.icon size={18} strokeWidth={1.7} />
                  </span>
                  <span className={styles.deviceText}>
                    <span className={styles.deviceName}>
                      {d.name}
                      {d.current && <span className={styles.here}>{tp.thisDevice}</span>}
                    </span>
                    <span className={styles.fieldHint}>{d.detail}</span>
                  </span>
                  {!d.current && (
                    <button className={styles.ghost} onClick={() => disconnect(d.id)}>
                      <LogOut size={14} aria-hidden="true" />
                      <span className={styles.disconnectWord}>{tp.disconnect}</span>
                    </button>
                  )}
                </li>
              ))}
            </ul>
            {(devices.length > DEVICES_SHOWN || others.length > 1) && (
              <div className={styles.deviceActions}>
                {devices.length > DEVICES_SHOWN && (
                  <button className={styles.ghost} onClick={() => setAllDevices((v) => !v)} aria-expanded={allDevices}>
                    {allDevices ? tp.fewerDevices : tp.moreDevices(devices.length - DEVICES_SHOWN)}
                  </button>
                )}
                {others.length > 1 &&
                  (leaveAll ? (
                    <span className={styles.confirmRow} role="group" aria-label={tp.disconnectOthers}>
                      <button className={styles.danger} onClick={disconnectOthers}>
                        <LogOut size={14} aria-hidden="true" />
                        {tp.disconnectOthersConfirm(others.length)}
                      </button>
                      <button className={styles.ghost} onClick={() => setLeaveAll(false)}>
                        {t.common.cancel}
                      </button>
                    </span>
                  ) : (
                    <button className={styles.ghost} onClick={() => setLeaveAll(true)}>
                      <LogOut size={14} aria-hidden="true" />
                      {tp.disconnectOthers}
                    </button>
                  ))}
              </div>
            )}
          </Section>

          {/* Adding a device: a TV by its code, a phone by a QR code shown here. */}
          {server && (
            <div className={styles.add}>
              <div className={styles.addTv}>
                <span className={styles.addIcon} aria-hidden="true">
                  <Tv size={20} strokeWidth={1.7} />
                </span>
                <span className={styles.addText}>
                  <strong>{tp.connectTv}</strong>
                  {tp.connectTvHint}
                </span>
                <Link to="/appareil" className={buttonClass('secondary', 'sm')}>
                  {tp.connectTvAction}
                </Link>
              </div>
              <div id={PHONE_ANCHOR} ref={phoneBox}>
                <PhoneSignIn onUsed={loadDevices} />
              </div>
            </div>
          )}

          {/* ---------- One's data (audit V1, 7.6) ---------- */}
          {server && (
            <Section id="donnees" title={t.account.dataExport.title} hint={t.account.dataExport.hint}>
              <div className={styles.fieldBlock}>
                <DataExport />
              </div>
            </Section>
          )}
        </div>
      </div>

      {/* Every change saves at once: confirmed here, in sight wherever the page is scrolled. */}
      <div className={styles.status}>
        {error ? (
          <span className={styles.statusError} role="alert">
            {error}
          </span>
        ) : (
          <span className={styles.saved} data-on={saved ? '' : undefined} key={saved} role="status">
            <Check size={14} strokeWidth={3} aria-hidden="true" />
            {tp.saved}
          </span>
        )}
      </div>
    </div>
  )
}
