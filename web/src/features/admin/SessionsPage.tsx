import { ArrowRight, Clock, Cpu, Gauge, Globe, House, Info, Square } from 'lucide-react'
import { lazy, Suspense, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { titlePath } from '../../lib/routes'
import { Photo } from '../../components/Photo'
import { art } from '../../design/scenes'
import { formatDate, formatNumber, formatRuntime, t } from '../../i18n'
import type { PlaybackMode, PlaybackSession } from '../../data/types'
import styles from './SessionsPage.module.css'
import { fmtBitrate, fmtClock } from './format'
import { useLiveSessions } from './live'
import { PlaybackStage } from './DashboardPage'
import { useAdminSessions, useItemImage } from '../../lib/adminSessions'
import type { AdminSessionView } from '../../lib/adminSessions'
import type { Probe } from '../../lib/serverAdmin'
import { useServerSession } from '../../lib/serverSession'
import { modeMeta } from './status'
import { ModePill, PageHeader, Segmented } from './ui'
import { PlayHistory } from './PlayHistory'
import { useActiveModules } from '../../lib/catalog'

const DoctorPanel = lazy(() => import('../doctor/DoctorPanel').then((m) => ({ default: m.DoctorPanel })))

const swatch: Record<PlaybackMode, string> = {
  direct_play: 'var(--success)',
  remux: 'var(--info)',
  transcode: 'var(--warning)',
}

/** One track of the playback plan: what comes in, what goes out, and whether it was touched. */
function Track({ label, source, output, order }: { label: string; source: string; output: string; order: number }) {
  const ts = t.server.sessions
  const kept = output === ts.tracks.original || output.startsWith(ts.tracks.copy)
  return (
    <li className={styles.track} data-kept={kept || undefined} style={{ '--i': order } as CSSProperties}>
      <span className={styles.trackLabel}>{label}</span>
      <span className={styles.trackSource}>{source}</span>
      <span className={styles.flow} aria-hidden="true">
        <span className={styles.flowLine} />
        <ArrowRight size={14} className={styles.flowArrow} />
      </span>
      <span className={styles.trackOutput}>
        <span className={styles.trackState}>{kept ? ts.kept : ts.converted}</span>
        {output === ts.tracks.original ? ts.originalStream : output}
      </span>
    </li>
  )
}

/** How long ago a session began: « 4 min », « 1 h 12 min ». */
function since(iso: string) {
  const m = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 60_000))
  const ts = t.server.sessions
  return m < 1 ? ts.moment : formatRuntime(m * 60_000)
}

function SessionCard({ s, order, live }: { s: PlaybackSession; order: number; live?: AdminSessionView }) {
  const image = useItemImage(live?.itemId) ?? live?.image
  const doctorOn = useActiveModules().has('playback.doctor') // i18n-ignore: module id
  const ts = t.server.sessions
  return (
    <article className={styles.card} aria-labelledby={`${s.id}-title`} style={{ '--i': order } as CSSProperties}>
      {/* What is playing: the image, who, where, how far. */}
      <div className={styles.visual}>
        <span className={styles.media}>
          <Photo
            name={s.art?.name}
            kind={s.art?.kind ?? 'still'}
            sizes="(min-width: 1400px) 520px, 40vw" // i18n-ignore: CSS sizes
            fallback={art.frontier}
            focusY={0.2}
            className={styles.art}
          />
          {image && <img className={styles.realArt} src={image} alt="" decoding="async" />}
        </span>
        <span className={styles.shade} />
        <div className={styles.visualTop}>
          <ModePill mode={s.mode} />
          <span className={styles.chip}>
            {s.network === 'remote' ? <Globe size={12} aria-hidden="true" /> : <House size={12} aria-hidden="true" />}
            {s.network === 'remote' ? t.server.overview.remote : t.server.overview.local}
          </span>
          {live ? live.stateLabel !== ts.states.playing && <span className={styles.chip}>{live.stateLabel}</span> : s.state === 'paused' && <span className={styles.chip}>{t.server.overview.paused}</span>}
          {live?.startedAt && (
            <span className={styles.chip} title={ts.startedAt(formatDate(live.startedAt, { hour: '2-digit', minute: '2-digit' }))}>
              <Clock size={12} aria-hidden="true" /> {ts.since(since(live.startedAt))}
            </span>
          )}
        </div>
        <div className={styles.visualBody}>
          <h2 id={`${s.id}-title`} className={styles.title}>
            {/* A film opens its page; an episode's series is not named by the server yet. */}
            {live?.itemId && !s.subtitle ? (
              <Link to={titlePath(live.itemId)} viewTransition className={styles.titleLink}>
                {s.title}
              </Link>
            ) : (
              s.title
            )}
            {s.subtitle && <span className={styles.subtitle}> · {s.subtitle}</span>}
          </h2>
          <div className={styles.who}>
            <span className={styles.avatar} aria-hidden="true">
              {s.user[0]}
            </span>
            <span className={styles.whoText}>
              <span className={styles.user}>{s.user}</span>
              <span className={styles.device}>
                {s.device} · {s.client}
              </span>
            </span>
          </div>
          <div className={styles.progress}>
            <span className="tabular">{fmtClock(s.position)}</span>
            <span className={styles.bar} data-live={s.state === 'playing' || undefined}>
              <span style={{ transform: `scaleX(${s.position / s.duration})` }} />
            </span>
            <span className="tabular">{fmtClock(s.duration)}</span>
          </div>
        </div>
      </div>

      {/* How it is served: the playback plan, track by track, and why. */}
      <div className={styles.plan}>
        <header className={styles.planHead}>
          <h3 className={styles.planTitle}>{ts.plan}</h3>
          <span className={styles.planHint}>{modeMeta(s.mode).hint}</span>
        </header>

        <ul className={styles.tracks}>
          <Track label={ts.video} {...s.video} order={0} />
          <Track label={ts.audio} {...s.audio} order={1} />
          {s.subtitles && <Track label={ts.subtitles} {...s.subtitles} order={2} />}
        </ul>

        <div className={styles.why}>
          <p className={styles.whyTitle}>
            <Info size={14} aria-hidden="true" /> {ts.why}
          </p>
          <ul className={styles.reasons}>
            {s.reasons.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          {live && doctorOn && (
            <Suspense fallback={null}>
              <DoctorPanel sessionId={s.id} who="device" admin />
            </Suspense>
          )}
        </div>

        <footer className={styles.planFoot}>
          {!live && (
            <span className={styles.metric}>
              <Gauge size={14} aria-hidden="true" />
              <span className="tabular">{fmtBitrate(s.bitrateKbps)}</span>
            </span>
          )}
          {s.encoder && (
            <span className={styles.metric}>
              <Cpu size={14} aria-hidden="true" />
              {s.encoder}
              {s.card && (
                <span className={styles.onCard} title={ts.onCard}>
                  {s.card}
                </span>
              )}
              {s.transcodeSpeed != null && (
                <span className={styles.speed} data-slow={live?.slow || undefined} title={live?.slow ? ts.slow : undefined}>
                  {ts.speed(formatNumber(s.transcodeSpeed, 1))}
                </span>
              )}
            </span>
          )}
          {!live && (
            <button className={styles.stop}>
              <Square size={11} fill="currentColor" aria-hidden="true" />
              {ts.stop}
            </button>
          )}
        </footer>
      </div>
    </article>
  )
}

/** Sessions on a real server: what it reports, nothing else (no outgoing bitrate: not measured). */
function LiveSessions() {
  const plays = useAdminSessions()
  const [filter, setFilter] = useState<'all' | PlaybackMode>('all')
  const all = plays.items
  const shown = filter === 'all' ? all : all.filter((s) => s.mode === filter)
  const probe: Probe<unknown[]> = plays.status === 'ok' ? { state: 'ok', data: all } : { state: plays.status }
  const ts = t.server.sessions
  return (
    <>
      <PageHeader
        title={ts.title}
        description={`${all.length ? ts.count(all.length) : ''}${ts.lead}`}
        actions={
          all.length > 0 && (
            <Segmented
              label={ts.filter}
              value={filter}
              onChange={setFilter}
              options={[
                { id: 'all', label: ts.all, count: all.length },
                ...(['direct_play', 'remux', 'transcode'] as PlaybackMode[]).map((m) => ({
                  id: m,
                  label: modeMeta(m).label,
                  count: all.filter((s) => s.mode === m).length,
                  swatch: swatch[m],
                })),
              ]}
            />
          )
        }
      />
      {all.length === 0 ? (
        <PlaybackStage plays={probe} />
      ) : (
        <div className={styles.list} key={filter}>
          {shown.map((s, i) => (
            <SessionCard key={s.id} s={s} live={s} order={i} />
          ))}
          {shown.length === 0 && <p className={styles.empty}>{t.server.sessions.empty}</p>}
        </div>
      )}
      <div className={styles.history}>
        <PlayHistory limit={30} manage />
      </div>
    </>
  )
}

export function SessionsPage() {
  const session = useServerSession()
  return session.state === 'signed_in' && session.me.role === 'admin' ? <LiveSessions /> : <DemoSessions />
}

function DemoSessions() {
  const sessions = useLiveSessions()
  const [filter, setFilter] = useState<'all' | PlaybackMode>('all')
  const shown = filter === 'all' ? sessions : sessions.filter((s) => s.mode === filter)
  const total = sessions.reduce((a, s) => a + s.bitrateKbps, 0)
  const ts = t.server.sessions

  return (
    <>
      <PageHeader
        title={ts.title}
        description={`${ts.demoCount(sessions.length, fmtBitrate(total))}${ts.lead}`}
        actions={
          <Segmented
            label={ts.filter}
            value={filter}
            onChange={setFilter}
            options={[
              { id: 'all', label: ts.all, count: sessions.length },
              ...(['direct_play', 'remux', 'transcode'] as PlaybackMode[]).map((m) => ({
                id: m,
                label: modeMeta(m).label,
                count: sessions.filter((s) => s.mode === m).length,
                swatch: swatch[m],
              })),
            ]}
          />
        }
      />
      <div className={styles.list} key={filter}>
        {shown.map((s, i) => (
          <SessionCard key={s.id} s={s} order={i} />
        ))}
        {shown.length === 0 && <p className={styles.empty}>{t.server.sessions.empty}</p>}
      </div>
    </>
  )
}
