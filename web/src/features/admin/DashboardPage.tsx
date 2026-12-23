import { AlertTriangle, ArrowDownToLine, ArrowRight, BookOpen, Check, Clapperboard, Film, FolderPlus, ListChecks, Lock, MonitorPlay, Music, RefreshCw, RotateCcw, Server, Tv, Video } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useState } from 'react'
import type { CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import { Button } from '../../design/primitives/Button'
import { art } from '../../design/scenes'
import { formatBytes, t } from '../../i18n'
import { useItemImage } from '../../lib/adminSessions'
import { DEMO } from '../../lib/demo'
import type { ApiLibrary, Probe } from '../../lib/serverAdmin'
import { useServerSession } from '../../lib/serverSession'
import { FirstSteps } from './FirstSteps'
import { PlayHistory } from './PlayHistory'
import { SecondFactorTip } from './SecondFactorTip'
import styles from './DashboardPage.module.css'
import live from './LiveDashboard.module.css'
import { fmtClock } from './format'
import { useDemoOverview, useServerOverview } from './overview'
import type { Overview, Play } from './overview'
import { CountUp, ModePill } from './ui'

/*
 * The overview: one page, whatever answers (overview.ts). On a real server
 * only what it reports; a part it does not report yet says so, and is never
 * filled with examples.
 */

const kindIcon: Record<ApiLibrary['kind'], LucideIcon> = { movies: Film, series: Tv, music: Music, books: BookOpen, personal: Video, private: Lock }
const kindHue: Record<ApiLibrary['kind'], string> = { movies: '#ff5a5f', series: '#7c8cff', music: '#d66bc4', books: 'var(--hue-books)', personal: '#2fbf8f', private: '#8b8b93' }

/** The overview: the server's when signed in as its admin; the demo's when there is no server. */
export function DashboardPage() {
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  return DEMO && !admin ? <DemoDashboard /> : <ServerDashboard />
}

function ServerDashboard() {
  return <Dashboard o={useServerOverview()} history />
}

function DemoDashboard() {
  return <Dashboard o={useDemoOverview()} />
}

/** The sessions reported, or why there are none: never examples. */
export function PlaybackStage({ plays }: { plays: Probe<unknown[]> }) {
  const tl = t.server.overview.live
  return (
    <div className={live.stage}>
      <span className={live.stageIcon} aria-hidden="true">
        <MonitorPlay size={26} strokeWidth={1.6} />
      </span>
      <div className={live.stageText}>
        {plays.state === 'ok' && plays.data.length > 0 ? (
          <>
            <b>{tl.playing(plays.data.length)}</b>
            <span>{tl.playingHint}</span>
          </>
        ) : plays.state === 'ok' ? (
          <>
            <b>{tl.nobody}</b>
            <span>{tl.nobodyHint}</span>
          </>
        ) : plays.state === 'loading' ? (
          <b>{tl.readingSessions}</b>
        ) : (
          <>
            <b>{tl.notPublished}</b>
            <span>{tl.notPublishedHint}</span>
          </>
        )}
      </div>
    </div>
  )
}

function PlayCard({ p, order }: { p: Play; order: number }) {
  const image = useItemImage(p.itemId)
  return (
    <Link to="/admin/sessions" viewTransition className={live.play} style={{ '--i': order } as CSSProperties}>
      {image ? (
        <img className={live.playArt} src={image} alt="" decoding="async" />
      ) : (
        // i18n-ignore: CSS sizes
        p.art && <Photo name={p.art.name} kind={p.art.kind} sizes="(min-width: 1400px) 420px, 45vw" fallback={art.frontier} focusY={0.25} className={live.playArt} />
      )}
      <span className={live.playShade} aria-hidden="true" />
      <span className={live.playTop}>
        <ModePill mode={p.mode} />
        {p.stateLabel && <span className={live.playChip}>{p.stateLabel}</span>}
      </span>
      <span className={live.playBody}>
        <span className={live.playWho}>
          <b>{p.user}</b> · {p.device}
        </span>
        <span className={live.playTitle}>
          {p.title}
          {p.subtitle && <small> · {p.subtitle}</small>}
        </span>
        <span className={live.playProgress}>
          <span className="tabular">{fmtClock(p.position)}</span>
          <span className={live.playBar}>
            <span style={{ transform: `scaleX(${Math.min(1, p.position / p.duration)})` }} />
          </span>
          <span className="tabular">{fmtClock(p.duration)}</span>
        </span>
      </span>
    </Link>
  )
}

/** `history`: a real server, whose finished plays come after the live ones. */
function Dashboard({ o, history }: { o: Overview; history?: boolean }) {
  const [scan, setScan] = useState<'idle' | 'running' | 'done' | 'failed'>('idle')
  const [busy, setBusy] = useState<string | null>(null)
  const tx = t.server.overview
  const tl = tx.live
  const libs = o.libraries ?? []
  const plays = o.plays.state === 'ok' ? o.plays.data : []
  const issues = o.chips.filter((c) => c.tone !== 'ok').length

  const scanAll = async () => {
    if (scan === 'running' || !o.scanAll) return
    setScan('running')
    try {
      await o.scanAll()
      setScan('done')
    } catch {
      setScan('failed')
    }
    window.setTimeout(() => setScan('idle'), 4000)
  }

  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <div>
          <h1 className={styles.title}>{tx.title}</h1>
          <p className={styles.summary}>
            <span className={styles.liveDot} aria-hidden="true" />
            <span>
              <CountUp value={o.titles} /> {tl.titlesIn(o.titles, libs.length)}
            </span>
            <span className={styles.sep} aria-hidden="true" />
            <span>{tl.jobsRunning(o.jobsRunning)}</span>
            {o.downloads > 0 && (
              <>
                <span className={styles.sep} aria-hidden="true" />
                <span>{tl.downloads(o.downloads)}</span>
              </>
            )}
          </p>
        </div>
        {o.scanAll && (
          <Button
            variant="subtle"
            onClick={scanAll}
            aria-live="polite"
            icon={scan === 'done' ? <Check size={16} className={styles.done} /> : <RefreshCw size={16} className={scan === 'running' ? styles.spin : undefined} />}
          >
            {scan === 'done' ? tl.scansQueued : scan === 'failed' ? tl.scanRefused : tx.scanAll}
          </Button>
        )}
      </header>

      {/* One line for the whole system: each part, its state, a door to it. */}
      <nav className={styles.status} aria-label={tx.systemState}>
        <span className={styles.statusLead} data-tone={issues ? 'warn' : 'ok'}>
          {issues ? <AlertTriangle size={15} aria-hidden="true" /> : <Check size={15} aria-hidden="true" />}
          {issues ? tx.toCheck(issues) : tx.allGood}
        </span>
        {o.chips.map((c, i) => (
          <Link key={c.label} to={c.to} viewTransition className={styles.chip} data-tone={c.tone} title={c.detail} style={{ '--i': i } as CSSProperties}>
            <span className={styles.chipDot} aria-hidden="true" />
            {c.label}
            <span className={styles.chipDetail}>{c.detail}</span>
          </Link>
        ))}
      </nav>

      {history && <FirstSteps />}
      {history && <SecondFactorTip />}

      {/* ---------- Now playing ---------- */}
      <section className={styles.block} aria-labelledby="now-playing">
        <div className={styles.blockHead}>
          <h2 id="now-playing" className={styles.blockTitle}>
            {tx.nowPlaying}
          </h2>
          {plays.length > 0 && (
            <Link to="/admin/sessions" viewTransition className={styles.more}>
              {tx.details} <ArrowRight size={14} aria-hidden="true" />
            </Link>
          )}
        </div>
        {plays.length > 0 ? (
          <div className={live.plays}>
            {plays.slice(0, 4).map((p, i) => (
              <PlayCard key={p.id} p={p} order={i} />
            ))}
          </div>
        ) : (
          <PlaybackStage plays={o.plays} />
        )}
      </section>

      {history && <PlayHistory limit={6} more />}

      <div className={styles.columns}>
        {/* ---------- To handle ---------- */}
        <section className={`${styles.block} ${styles.card}`} aria-labelledby="attention">
          <div className={styles.blockHead}>
            <h2 id="attention" className={styles.blockTitle}>
              {tx.toHandle}
              {o.attention.length > 0 && <span className={styles.badge}>{o.attention.length}</span>}
            </h2>
          </div>
          {o.attention.length === 0 ? (
            <div className={live.calm}>
              <span className={live.calmIcon} aria-hidden="true">
                <Check size={22} strokeWidth={2.6} />
              </span>
              <b>{tl.nothing}</b>
              <span>{tl.nothingHint}</span>
            </div>
          ) : (
            <ul className={styles.attention}>
              {o.attention.map((a, i) => {
                const Icon = a.icon
                return (
                  <li key={a.id} className={styles.attnRow} style={{ '--i': i } as CSSProperties}>
                    <span className={styles.attnIcon} data-tone={a.tone}>
                      <Icon size={18} strokeWidth={1.8} aria-hidden="true" />
                    </span>
                    <span className={styles.attnText}>
                      <span className={styles.attnTitle}>{a.title}</span>
                      <span className={styles.attnDetail}>{a.detail}</span>
                    </span>
                    {'to' in a.action ? (
                      <Link to={a.action.to} viewTransition className={styles.attnAction}>
                        {a.action.label}
                      </Link>
                    ) : (
                      <button
                        className={styles.attnAction}
                        disabled={busy === a.id}
                        onClick={() => {
                          if (!('run' in a.action)) return
                          setBusy(a.id)
                          a.action
                            .run()
                            .catch(() => {})
                            .finally(() => setBusy(null))
                        }}
                      >
                        <RotateCcw size={13} aria-hidden="true" />
                        {a.action.label}
                      </button>
                    )}
                  </li>
                )
              })}
            </ul>
          )}
        </section>

        <div className={styles.side}>
          {/* ---------- Libraries ---------- */}
          <section className={`${styles.block} ${styles.card}`} aria-labelledby="libs">
            <div className={styles.blockHead}>
              <h2 id="libs" className={styles.blockTitle}>
                {tl.libraries}
              </h2>
              <Link to="/admin/bibliotheques" viewTransition className={styles.more}>
                {tl.manage} <ArrowRight size={14} aria-hidden="true" />
              </Link>
            </div>
            {o.libraries === null ? (
              <p className={live.muted}>{tl.readingLibraries}</p>
            ) : libs.length === 0 ? (
              <Link to="/admin/bibliotheques" viewTransition className={live.first}>
                <FolderPlus size={20} aria-hidden="true" />
                <span>
                  <b>{tl.firstLibrary}</b>
                  <small>{tl.firstLibraryHint}</small>
                </span>
                <ArrowRight size={16} aria-hidden="true" />
              </Link>
            ) : (
              <ul className={live.libs}>
                {libs.map((l, i) => {
                  const Icon = kindIcon[l.kind] ?? Clapperboard
                  return (
                    <li key={l.id} style={{ '--hue': kindHue[l.kind], '--i': i } as CSSProperties}>
                      <span className={live.libIcon} aria-hidden="true">
                        <Icon size={17} />
                      </span>
                      <span className={live.libText}>
                        <b>{l.name}</b>
                        <small>
                          {l.kind === 'music' ? tl.albums(l.titles) : l.kind === 'books' ? tl.books(l.titles) : l.kind === 'personal' || l.kind === 'private' ? tl.videos(l.titles) : tl.titles(l.titles)}
                          {l.sizeBytes ? ` · ${formatBytes(l.sizeBytes)}` : ''}
                          {l.down > 0 && <span className={live.down}> · {tl.sourcesOffline(l.down)}</span>}
                          {l.scan === null && l.lastScan && ` · ${tl.scannedAgo(l.lastScan)}`}
                        </small>
                        {l.scan !== null && (
                          <span className={live.scan} aria-label={tl.scanning}>
                            <span style={{ transform: `scaleX(${l.scan})` }} />
                          </span>
                        )}
                      </span>
                      <span className={live.libState} data-tone={l.down ? 'warn' : l.scan !== null ? 'busy' : 'ok'}>
                        {l.scan !== null ? tl.scanShort : l.down ? tl.partial : tl.online}
                      </span>
                    </li>
                  )
                })}
              </ul>
            )}
          </section>

          {/* ---------- Work in progress ---------- */}
          <section className={`${styles.block} ${styles.card}`} aria-labelledby="work">
            <div className={styles.blockHead}>
              <h2 id="work" className={styles.blockTitle}>
                {tl.work}
              </h2>
              <Link to="/admin/taches" viewTransition className={styles.more}>
                <ListChecks size={14} aria-hidden="true" /> {tx.tasks}
              </Link>
            </div>
            {o.work.length === 0 ? (
              <p className={live.muted}>{tl.idle}</p>
            ) : (
              <ul className={live.work}>
                {o.work.map((w) => (
                  <li key={w.id}>
                    {w.kind === 'download' ? <ArrowDownToLine size={15} aria-hidden="true" /> : <Server size={15} aria-hidden="true" />}
                    <span className={live.workName}>{w.name}</span>
                    {w.progress != null ? (
                      <>
                        <span className={live.bar}>
                          <span style={{ transform: `scaleX(${w.progress})` }} />
                        </span>
                        <span className="tabular">{t.server.ui.percent(Math.round(w.progress * 100))}</span>
                      </>
                    ) : (
                      <span className={live.waiting}>{w.running ? t.server.jobStates.running : t.server.jobStates.queued}</span>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      </div>
    </div>
  )
}
