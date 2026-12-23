import { Check, Eye, EyeOff, LogOut, ShieldCheck } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { Module } from '../../lib/catalog'
import { useMegaDebrid } from '../../lib/downloads'
import styles from './ModuleSetup.module.css'
import { BookTranslationSetup } from './BookTranslationSetup'
import { Playlists } from './Playlists'
import { SubtitleTranslationSetup } from './SubtitleTranslationSetup'
import { TvSources } from './TvSources'
import { Switch } from '../../design/primitives/Switch'
import { t } from '../../i18n'

/**
 * A module's own set-up screen, when the generic settings are not enough:
 * shown in the activation flow, then in the module's panel. onReady fires
 * once the module has what it needs (account linked, box paired).
 */
export function ModuleSetup({ m, source, onSet, onReady, focus }: { m: Module; source: 'server' | 'demo'; onSet: (settings: Record<string, unknown>) => Promise<unknown>; onReady?: () => void; focus?: boolean }) {
  if (m.id === 'debrid.megadebrid') return <MegaDebridAccount source={source} onReady={onReady} focus={focus} /> // i18n-ignore: module id
  if (m.id === 'livetv.freebox') return <TvSources only="freebox" onLinked={onReady} inModule /> // i18n-ignore: module id
  if (m.id === 'livetv.iptv') return <Playlists /> // i18n-ignore: module id
  if (m.id === 'books.translate') return <BookTranslationSetup m={m} onSet={onSet} onReady={onReady} /> // i18n-ignore: module id
  if (m.id === 'subtitles.ai') return <SubtitleTranslationSetup onReady={onReady} /> // i18n-ignore: module id
  return null
}

function MegaDebridAccount({ source, onReady, focus }: { source: 'server' | 'demo'; onReady?: () => void; focus?: boolean }) {
  const md = useMegaDebrid(source)
  const [login, setLogin] = useState('')
  const [password, setPassword] = useState('')
  const [shown, setShown] = useState(false)
  const [busy, setBusy] = useState(false)
  const ready = useRef(onReady)
  useEffect(() => {
    ready.current = onReady
  })
  useEffect(() => {
    if (md.connected) ready.current?.()
  }, [md.connected])

  const tm = t.server.modules.megaDebrid
  if (!md.loaded) return <p className={styles.loading}>{tm.reading}</p>

  if (md.connected)
    return (
      <div className={styles.wrap}>
        <div className={styles.account}>
          <span className={styles.ok} aria-hidden="true">
            <Check size={16} strokeWidth={3} />
          </span>
          <span className={styles.who}>
            <b>{md.account || tm.linked}</b>
            <small>{md.premiumUntil ? tm.premiumUntil(md.premiumUntil) : tm.premiumLinked}</small>
          </span>
          <button className={styles.unlink} onClick={md.unlink}>
            <LogOut size={14} aria-hidden="true" /> {tm.unlink}
          </button>
        </div>
        <div className={styles.routes}>
          <label className={styles.route}>
            <span>
              <b>{tm.torrents}</b>
              <small>{tm.torrentsHint}</small>
            </span>
            <Switch checked={md.routeTorrents} onChange={(on) => md.routes({ route_torrents: on })} hue="var(--hue)" />
          </label>
          <label className={styles.route}>
            <span>
              <b>{tm.hosters}</b>
              <small>{tm.hostersHint}</small>
            </span>
            <Switch checked={md.routeHosters} onChange={(on) => md.routes({ route_hosters: on })} hue="var(--hue)" />
          </label>
        </div>
        {md.error && <p className={styles.error}>{md.error}</p>}
      </div>
    )

  return (
    <form
      className={styles.wrap}
      onSubmit={(e) => {
        e.preventDefault()
        if (!login.trim() || !password || busy) return
        setBusy(true)
        md.connect(login.trim(), password)
          .then(() => setPassword(''))
          .catch(() => {})
          .finally(() => setBusy(false))
      }}
    >
      <label className={styles.field}>
        <span>{tm.login}</span>
        <input className={styles.input} value={login} onChange={(e) => setLogin(e.target.value)} autoComplete="username" autoFocus={focus} spellCheck={false} />
      </label>
      <label className={styles.field}>
        <span>{tm.password}</span>
        <span className={styles.pass}>
          <input
            className={styles.input}
            type={shown ? 'text' : 'password'}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="current-password"
          />
          <button type="button" className={styles.eye} onClick={() => setShown((v) => !v)} aria-label={shown ? tm.hidePassword : tm.showPassword}>
            {shown ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
        </span>
      </label>
      {md.error && <p className={styles.error}>{md.error}</p>}
      <button type="submit" className={styles.connect} disabled={!login.trim() || !password || busy}>
        {busy ? tm.connecting : tm.link}
      </button>
      <p className={styles.note}>
        <ShieldCheck size={15} aria-hidden="true" />
        <span>{tm.note}</span>
      </p>
    </form>
  )
}
