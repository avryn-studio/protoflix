import { Antenna, Check, ListVideo, Radio, RefreshCw, Router, Tv, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { put, resource, useResource } from '../../api/store'
import { useLocation } from 'react-router-dom'
import { ApiError } from '../../lib/api'
import { freeboxApi } from '../../lib/livetv'
import { ModuleOffNote } from './ModuleOffNote'
import { Playlists } from './Playlists'
import { useServerSession } from '../../lib/serverSession'
import type { FreeboxStatus, FreeboxUpdate } from '../../lib/livetv'
import { freeboxCounts, tvSources, useTvSources } from '../../lib/tvsources'
import styles from './TvSources.module.css'
import { Segmented } from './ui'
import { errorText } from '../../api/errors'
import { Switch } from '../../design/primitives/Switch'
import { Button } from '../../design/primitives/Button'
import { t } from '../../i18n'

/**
 * The server's Freebox, when the API answers (admin session on a real
 * server); null means the page runs on its demo state. While pairing, the
 * state follows the server's events (pairing answered on the box, imports).
 */
/* The box's state: the server pushes every change (tv.freebox.status carries the whole state). */
const freeboxResource = resource<[], FreeboxStatus>({
  name: 'tv-freebox',
  fetch: () => freeboxApi.status(),
  fresh: 60_000,
  events: { 'tv.freebox.status': (_, payload) => payload as FreeboxStatus, 'modules.updated': 'signal' },
  // Stands in for the stream only while it is down.
  poll: 5_000,
})

function useFreeboxServer() {
  const snap = useResource(freeboxResource)
  // Switched off in the catalogue: a real server, with nothing to show yet.
  const disabled = snap.error instanceof ApiError && snap.error.code === 'module_disabled'
  const status = disabled ? null : (snap.data ?? null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const load = () => void snap.refresh()

  const run = (call: () => Promise<FreeboxStatus | void>) => {
    setError('')
    setBusy(true)
    call()
      .then((next) => (next ? put(freeboxResource, [], next) : load()))
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return {
    status,
    disabled,
    error,
    busy,
    pair: () => run(freeboxApi.pair),
    cancel: () => run(freeboxApi.cancelPairing),
    unpair: () => run(freeboxApi.unpair),
    update: (patch: FreeboxUpdate) => run(() => freeboxApi.update(patch)),
    refresh: () => run(() => freeboxApi.refresh({ channels: true, guide: true })),
  }
}

/** Free XMLTV guide of the French channels (xmltvfr.fr), refreshed every day. */
// i18n-ignore: URL
const FREE_GUIDE = 'https://xmltvfr.fr/xmltv/xmltv.xml.gz'

/**
 * Live TV sources for the whole server. The Freebox comes first: on a server
 * hosted behind one, its channels and guide are a pairing away.
 */
/** `inModule`: drawn in the module's own detail, which already says whether it is on: no note sending there. */
export function TvSources({ only, onLinked, inModule }: { only?: 'freebox'; onLinked?: () => void; inModule?: boolean } = {}) {
  const tv = useTvSources()
  const server = useFreeboxServer()
  const live = server.status
  // One view for both modes: the server's status when there is one, else the demo state.
  const fb = live
    ? {
        state: live.state,
        model: live.model || 'Freebox',
        host: live.host,
        channels: live.channels,
        scope: live.scope,
        epg: live.epg,
        pvr: live.pvr,
        maxStreams: live.max_streams,
      }
    : tv.freebox
  const counts = live ? { all: live.channels_all, tnt: live.channels_tnt } : freeboxCounts
  const timer = useRef(0)
  const root = useRef<HTMLElement>(null)
  const { hash } = useLocation()

  useEffect(() => {
    if (hash === '#tv') root.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }, [hash])
  useEffect(() => () => window.clearTimeout(timer.current), [])
  // Inside a module's set-up: tell it once the box is paired.
  const linked = useRef(onLinked)
  useEffect(() => {
    linked.current = onLinked
  })
  useEffect(() => {
    if (fb.state === 'linked' && !server.disabled) linked.current?.()
  }, [fb.state, server.disabled])

  const setDemo = (patch: Partial<typeof tv.freebox>) => tvSources.set((s) => ({ ...s, freebox: { ...s.freebox, ...patch } }))
  const setScope = (scope: 'all' | 'tnt') => (live ? server.update({ scope }) : setDemo({ scope, channels: freeboxCounts[scope] }))
  const setEpg = (epg: boolean) => (live ? server.update({ epg }) : setDemo({ epg }))
  const setPvr = (pvr: boolean) => (live ? server.update({ pvr }) : setDemo({ pvr }))
  const cancel = () => (live ? server.cancel() : setDemo({ state: 'detected' }))
  const unpair = () => (live ? server.unpair() : setDemo({ state: 'detected', channels: 0 }))

  // Pairing: the server asks the box for an app token; the owner confirms on the Freebox Server.
  // Demo: the confirmation arrives on its own after a few seconds.
  // With a server answering, the demo must never pretend: pairing waits for a real session.
  const session = useServerSession()
  const demoOnly = !live && session.state === 'signed_out'
  const pair = () => {
    if (live) return server.pair()
    if (demoOnly) return
    setDemo({ state: 'pending' })
    timer.current = window.setTimeout(() => setDemo({ state: 'linked', channels: freeboxCounts[tv.freebox.scope === 'tnt' ? 'tnt' : 'all'] }), 4500)
  }

  const tt = t.manage.tv
  const freebox = (
    <div className={styles.freebox} data-state={fb.state}>
      <div className={styles.fbHead}>
        <span className={styles.fbMark} aria-hidden="true">
          <Router size={22} />
        </span>
        <span className={styles.fbTitle}>
          {/* i18n-ignore: brand */}
          <b>Freebox</b>
          <small>
            {fb.state === 'linked' && (
              <>
                <span className={styles.dot} aria-hidden="true" /> {tt.linked(fb.model, fb.channels)}
              </>
            )}
            {fb.state === 'detected' && tt.detected(fb.model, fb.host)}
            {fb.state === 'pending' && tt.pending}
            {fb.state === 'denied' && tt.denied}
            {fb.state === 'absent' && tt.absent}
          </small>
        </span>
      </div>

      {(fb.state === 'detected' || fb.state === 'denied') && (
        <>
          <p className={styles.text}>
            {tt.intro}
          </p>
          <Button variant="contrast" size="md" onClick={pair} disabled={server.busy || demoOnly}>
            {fb.state === 'denied' ? tt.askAgain : live ? tt.pair : tt.simulate}
          </Button>
          {demoOnly && <p className={styles.hint}>{tt.demoHint}</p>}
        </>
      )}

      {fb.state === 'pending' && (
        <div className={styles.pending}>
          <span className={styles.lcd} aria-hidden="true">
            <span className={styles.lcdText}>{tt.lcd}</span>
            {!live && <span className={styles.lcdDemo}>{tt.lcdDemo}</span>}
            <span className={styles.lcdKeys}>
              <span>✓</span>
              <span>✗</span>
            </span>
          </span>
          <p>
            {tt.confirmBefore}
            {/* i18n-ignore: brand */}
            <b>Freebox Server</b>
            {tt.confirmAfter}
          </p>
          <Button variant="secondary" size="sm" onClick={cancel}>
            {t.common.cancel}
          </Button>
        </div>
      )}

      {(server.error || live?.last_error) && (
        <p className={styles.error} role="alert">
          {server.error || live?.last_error}
        </p>
      )}

      {fb.state === 'linked' && (
        <>
          <div className={styles.rows}>
            <div className={styles.row}>
              <span className={styles.rowIcon} aria-hidden="true">
                <Tv size={15} />
              </span>
              <span className={styles.rowText}>
                <b>{tt.channels}</b>
                <small>{tt.channelsHint}</small>
              </span>
              <Segmented
                label={tt.channelsLabel}
                value={fb.scope === 'tnt' ? 'tnt' : 'all'}
                onChange={setScope}
                options={[
                  { id: 'all', label: tt.all, count: counts.all },
                  { id: 'tnt', label: tt.tnt, count: counts.tnt },
                ]}
              />
            </div>
            <label className={styles.row}>
              <span className={styles.rowIcon} aria-hidden="true">
                <ListVideo size={15} />
              </span>
              <span className={styles.rowText}>
                <b>{tt.guide}</b>
                <small>{tt.guideHint}</small>
              </span>
              <Switch checked={fb.epg} onChange={(on) => setEpg(on)} />
            </label>
            <label className={styles.row}>
              <span className={styles.rowIcon} aria-hidden="true">
                <Radio size={15} />
              </span>
              <span className={styles.rowText}>
                <b>{tt.pvr}</b>
                <small>{tt.pvrHint}</small>
              </span>
              <Switch checked={fb.pvr} onChange={(on) => setPvr(on)} />
            </label>
          </div>
          <p className={styles.limit}>
            {tt.limit(fb.maxStreams)}
          </p>
          <span className={styles.actions}>
            {live && (
              <Button variant="secondary" size="sm" onClick={server.refresh} disabled={server.busy}>
                <RefreshCw size={14} aria-hidden="true" /> {tt.refresh}
              </Button>
            )}
            <Button variant="secondary" size="sm" onClick={unpair} disabled={server.busy}>
              <X size={14} aria-hidden="true" /> {tt.unpair}
            </Button>
          </span>
          {live && <p className={styles.hint}>{tt.unpairHint}</p>}
        </>
      )}
    </div>
  )
  const freeboxBlock = server.disabled && !inModule ? <ModuleOffNote id="livetv.freebox" text={tt.freeboxOff} /> : freebox // i18n-ignore: module id
  if (only) return freeboxBlock

  return (
    <section className={styles.wrap} id="tv" ref={root} aria-labelledby="tv-sources">
      <header className={styles.head}>
        <h2 id="tv-sources">{tt.title}</h2>
        <p>{tt.subtitle}</p>
      </header>

      <div className={styles.grid}>
        {freeboxBlock}

        {/* ---------- Other sources ---------- */}
        <div className={styles.others}>
          <label className={styles.source}>
            <span className={styles.rowIcon} aria-hidden="true">
              <Antenna size={15} />
            </span>
            <span className={styles.rowText}>
              <b>{tt.tuner}</b>
              <small>{tt.tunerHint}</small>
            </span>
            <Switch checked={tv.tuner} onChange={(on) => tvSources.set((s) => ({ ...s, tuner: on }))} />
          </label>
          {live || server.disabled ? (
            <Playlists />
          ) : (
          <label className={styles.field}>
            <span>
              <b>{tt.m3u}</b>
              <small>{tt.m3uHint}</small>
            </span>
            {/* i18n-ignore: example URL */}
            <input className={styles.input} placeholder="http://…/playlist.m3u" value={tv.m3u} onChange={(e) => tvSources.set((s) => ({ ...s, m3u: e.target.value }))} />
          </label>
          )}
          <label className={styles.field}>
            <span>
              <b>{tt.xmltv}</b>
              <small>{tt.xmltvHint}</small>
            </span>
            {live ? (
              <input
                key={live.xmltv_url}
                className={styles.input}
                placeholder="https://…/guide.xml.gz" // i18n-ignore: example URL
                defaultValue={live.xmltv_url}
                onBlur={(e) => e.target.value.trim() !== live.xmltv_url && server.update({ xmltv_url: e.target.value.trim() })}
              />
            ) : ( // i18n-ignore: example URL
              <input className={styles.input} placeholder="http://…/guide.xml" value={tv.xmltv} onChange={(e) => tvSources.set((s) => ({ ...s, xmltv: e.target.value }))} />
            )}
          </label>
          {live && !live.xmltv_url && (
            // A free guide covering the French channels, updated daily.
            <Button variant="secondary" size="sm" onClick={() => server.update({ xmltv_url: FREE_GUIDE })} disabled={server.busy}>
              {tt.freeGuide}
            </Button>
          )}
          {fb.state === 'linked' && (
            <p className={styles.ok}>
              <Check size={14} strokeWidth={3} aria-hidden="true" /> {tt.primary}
            </p>
          )}
        </div>
      </div>
    </section>
  )
}
