import { Link } from 'react-router-dom'
import { ArrowRight, BookOpen, Check, Clapperboard, Database, Disc3, FolderPlus, HardDrive, Music, RefreshCw, Settings2, Trash2, Tv, Video } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Button } from '../../design/primitives/Button'
import { buttonClass } from '../../design/primitives/buttonClass'
import type { Library } from '../../data/types'
import { librariesApi, scanAbort, useServerLibraries } from '../../lib/serverAdmin'
import type { ApiJob, ApiLibrary, PathTest } from '../../lib/serverAdmin'
import { ApiError } from '../../lib/api'
import { WriteNotice } from './FolderPicker'
import { TmdbCredit } from '../../components/ui/TmdbCredit'
import { Blank } from '../../components/Blank'
import { mediaSrc } from '../../lib/media'
import { jobLabel } from '../../lib/jobLabel'
import { libraryArt } from '../../data/mock'
import { AddFolder, LibraryWizard } from './LibraryWizard'
import type { KindId } from './LibraryWizard'
import { SOURCES_ANCHOR } from './modulesMeta'
import styles from './LibrariesPage.module.css'
import { formatBytes, formatNumber, formatRelative, formatTime, t } from '../../i18n'
import { useLiveLibraries } from './live'
import { ConfirmActions, CopyButton, CountUp, PageHeader, SourceStatePill } from './ui'
import { errorText } from '../../api/errors'
import { Switch } from '../../design/primitives/Switch'
import { Skeleton } from '../../design/primitives/Skeleton'
import { useOnServer } from '../../lib/library'
import { useResource } from '../../api/store'
import { FeaturePanel } from './FeaturePanel'
import { metadataApi, metadataSourcesResource } from './serverFeatures'
import type { ServerFeature } from './serverFeatures'
import { filesystemLabel } from './filesystem'
import { libraryCoversResource } from './libraryCovers'

/** Each kind's look; its label is read at render (t.manage.libraries.kinds). */
const kind: Record<Library['kind'], { icon: LucideIcon }> = {
  movies: {
    icon: Clapperboard,
  },
  series: {
    icon: Tv,
  },
  music: { icon: Music },
  books: { icon: BookOpen },
  personal: { icon: Video },
}

/* ---------- Server data, shaped for the cards ---------- */

const ago = (iso?: string | null) => formatRelative(iso)

/**
 * Jobs of one source: by their subject; jobs queued before the server
 * recorded subjects are matched on the path that ends their label.
 */
const ofSource = (src: { id: string; path: string }) => (j: ApiJob) => (j.subject ? j.subject.id === src.id : j.label_params?.path === src.path || j.label.endsWith(' ' + src.path))
const newest = (a: ApiJob, b: ApiJob) => b.created_at.localeCompare(a.created_at)

type LiveInfo = {
  api: ApiLibrary
  running?: ApiJob
  scheduled?: ApiJob
  /** ffprobe analysis after a scan (tracks, HDR, chapters). */
  analysis?: ApiJob
  /** Latest scans that stopped on purpose, one per source. */
  aborted: { job: ApiJob; path: string }[]
}

function toCard(l: ApiLibrary, jobs: ApiJob[]): { lib: Library; live: LiveInfo } {
  const sources = l.admin?.sources ?? []
  const mine = jobs.filter((j) => (j.subject ? j.subject.library_id === l.id : sources.some((s) => ofSource(s)(j))))
  const scans = mine.filter((j) => j.type === 'library.scan') // i18n-ignore: job type
  // A queued scan whose start is later (new files left to settle, retry) is
  // scheduled, not running: the card says when, and scans stay possible.
  const due = (j: ApiJob) => Date.parse(j.run_at) <= Date.now() + 1000
  const running = scans.find((j) => j.state === 'running' || (j.state === 'queued' && due(j)))
  const scheduled = scans.find((j) => (j.state === 'queued' || j.state === 'retry_wait') && !due(j))
  // i18n-ignore: job type
  const analysis = mine.find((j) => j.type === 'media.analyze' && (j.state === 'running' || j.state === 'queued'))
  const aborted: LiveInfo['aborted'] = []
  for (const src of sources) {
    const last = scans.filter(ofSource(src)).sort(newest)[0]
    if (last && last.state === 'failed' && last.error && scanAbort[last.error.code]) aborted.push({ job: last, path: src.path })
  }
  return {
    lib: {
      id: l.id,
      name: l.name,
      kind: l.kind === 'private' ? 'personal' : l.kind,
      itemCount: l.item_count,
      fileCount: l.admin?.file_count ?? 0,
      sizeBytes: l.admin?.size_bytes ?? 0,
      pendingMatches: l.admin?.pending_matches ?? 0,
      lastScan: ago(l.admin?.last_scan_at),
      sources: (l.admin?.sources ?? []).map((s) => {
        const disk = s.disk ? t.manage.libraries.disks[s.disk] : undefined
        return {
          id: s.id,
          path: s.path,
          state: s.state,
          // The kind of disk, else the file system without the server's own note of it (« local (ssd) »).
          lastSeen: s.state === 'online' ? (disk ?? (s.filesystem ? filesystemLabel(s.filesystem, true) : t.manage.libraries.online)) : t.manage.libraries.seen(ago(s.last_seen_online_at)),
          hint: disk && s.disk !== 'ssd' ? t.manage.libraries.readAhead : undefined,
        }
      }),
    },
    live: { api: l, running, scheduled, analysis, aborted },
  }
}

/* ---------- Managing a library: name, folders, removal ---------- */

function Manage({ live, onChange }: { live: LiveInfo; onChange: () => void }) {
  const l = live.api
  const [name, setName] = useState(l.name)
  const [adding, setAdding] = useState(false)
  const [confirmSource, setConfirmSource] = useState<string | null>(null)
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [error, setError] = useState('')
  const [closed, setClosed] = useState<PathTest | null>(null)
  const sources = l.admin?.sources ?? []
  const tl = t.manage.libraries

  const run = (p: Promise<unknown>, after?: () => void) =>
    p
      .then(() => {
        after?.()
        onChange()
      })
      .catch((e) => setError(errorText(e, 'libraries')))

  // A folder the server may not write to is refused: how to open it, in place.
  const accept = (on: boolean) => {
    setClosed(null)
    librariesApi.acceptDownloads(l.id, on).then(onChange, (e) => {
      const path = sources.find((s) => s.state === 'online')?.path
      if (!(e instanceof ApiError && e.code === 'library_read_only') || !path) return setError(errorText(e, 'libraries'))
      librariesApi.testPath(path).then(
        (test) => (test.write_problem ? setClosed(test) : setError(errorText(e, 'libraries'))),
        () => setError(errorText(e, 'libraries')),
      )
    })
  }

  return (
    <div className={styles.manage}>
      <form
        className={styles.row}
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim() && name.trim() !== l.name) run(librariesApi.rename(l.id, name.trim()))
        }}
      >
        <input className={styles.input} value={name} onChange={(e) => setName(e.target.value)} maxLength={80} aria-label={tl.nameLabel} />
        <Button type="submit" variant="subtle" size="sm" disabled={!name.trim() || name.trim() === l.name}>
          {tl.rename}
        </Button>
      </form>

      {/* Downloads bring films, series and music: never a book. */}
      {l.kind !== 'books' && (
        <label className={styles.accepts}>
          <span>
            <b>{tl.acceptsTitle}</b>
            <small>{tl.acceptsText}</small>
          </span>
          <Switch checked={!!l.accepts_downloads} onChange={accept} />
        </label>
      )}
      {closed && <WriteNotice test={closed} />}

      {l.kind !== 'music' && l.kind !== 'books' && (
        <label className={styles.accepts}>
          <span>
            <b>{tl.previewsTitle}</b>
            <small>{tl.previewsText}</small>
          </span>
          <Switch checked={!!l.admin?.previews_enabled} onChange={(on) => run(librariesApi.previews(l.id, on))} />
        </label>
      )}

      <ul className={styles.manageSources}>
        {sources.map((s) => (
          <li key={s.id}>
            <code className={styles.path} title={s.path}>
              {s.path}
            </code>
            <CopyButton text={s.path} />
            {confirmSource === s.id ? (
              <span className={styles.inlineConfirm}>
                {tl.removeSourceConfirm}
                <ConfirmActions
                  className={styles.inlineConfirm}
                  confirm={t.common.remove}
                  onConfirm={() => run(librariesApi.removeSource(l.id, s.id), () => setConfirmSource(null))}
                  onCancel={() => setConfirmSource(null)}
                  back={() => document.getElementById(`remove-${s.id}`)}
                />
              </span>
            ) : (
              <button
                id={`remove-${s.id}`}
                className={styles.iconBtn}
                disabled={sources.length <= 1}
                title={sources.length <= 1 ? tl.lastSource : tl.removeSource}
                aria-label={tl.removePath(s.path)}
                onClick={() => setConfirmSource(s.id)}
              >
                <Trash2 size={14} />
              </button>
            )}
          </li>
        ))}
      </ul>

      <div>
        <Button variant="subtle" size="sm" icon={<FolderPlus size={14} />} onClick={() => setAdding(true)}>
          {tl.addFolder}
        </Button>
      </div>
      {adding && (
        <AddFolder
          onClose={() => setAdding(false)}
          onPick={(p) =>
            librariesApi.addSource(l.id, p).then(() => {
              setError('')
              onChange()
            })
          }
        />
      )}

      {error && (
        <p className={styles.verdict} data-bad role="alert">
          {error}
        </p>
      )}

      <div className={styles.removeZone}>
        {confirmRemove ? (
          <span className={styles.inlineConfirm}>
            {tl.removeConfirm(l.name)}
            <Button size="sm" variant="subtle" onClick={() => run(librariesApi.remove(l.id))}>
              {tl.remove}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setConfirmRemove(false)}>
              {t.common.cancel}
            </Button>
          </span>
        ) : (
          <button className={styles.removeBtn} onClick={() => setConfirmRemove(true)}>
            <Trash2 size={14} aria-hidden="true" /> {tl.removeAsk}
          </button>
        )}
      </div>
    </div>
  )
}


/** The scan's phases; labels in t.manage.libraries.phases. */
const phases = ['discovery', 'analysis', 'metadata'] as const

/** The posters, covers or stills of its own titles, side by side; one that does not load gives its place up. */
function Covers({ api, icon }: { api: ApiLibrary; icon: LucideIcon }) {
  const { data } = useResource(libraryCoversResource, api.id, api.kind)
  const [gone, setGone] = useState<string[]>([])
  const urls = data?.urls.filter((u) => !gone.includes(u)) ?? []
  // Nothing to show yet, or no picture at all: a plain band with its kind.
  if (!data || urls.length === 0) return <Blank icon={icon} loading={!data} />
  return (
    <div className={styles.covers} data-shape={data.shape} aria-hidden="true">
      {urls.map((u, i) => (
        <img
          key={u}
          {...mediaSrc(u, data.shape === 'still' ? 'still' : 'poster')}
          sizes={data.shape === 'still' ? '260px' : '150px'}
          alt=""
          loading="lazy"
          decoding="async"
          style={{ '--n': i } as CSSProperties}
          onError={() => setGone((g) => [...g, u])}
        />
      ))}
    </div>
  )
}

/** The library's own artwork as a strip across the top of its card. */
function Banner({ lib, real }: { lib: Library; real?: ApiLibrary }) {
  const k = { ...kind[lib.kind], art: libraryArt[lib.kind] }
  const Icon = k.icon
  return (
    <div className={styles.banner} data-type={real ? 'drawn' : (k.art?.type ?? 'none')}>
      {real ? (
        <Covers api={real} icon={Icon} />
      ) : k.art ? (
        <div className={styles.strip} aria-hidden="true">
          {k.art.names.map((n, i) => (
            <img
              key={n}
              {...mediaSrc(n, k.art!.type)}
              sizes={k.art!.type === 'poster' ? '120px' : '260px'}
              alt=""
              loading="lazy"
              decoding="async"
              style={{ '--n': i } as CSSProperties}
            />
          ))}
        </div>
      ) : (
        <Icon className={styles.bannerGlyph} strokeWidth={1} aria-hidden="true" />
      )}
      <span className={styles.bannerShade} />
      <div className={styles.bannerBody}>
        <span className={styles.kindIcon} aria-hidden="true">
          <Icon size={18} strokeWidth={1.8} />
        </span>
        <div>
          <h2 className={styles.name}>{lib.name}</h2>
          <p className={styles.kindLabel}>{t.manage.libraries.kinds[lib.kind]}</p>
        </div>
        {lib.pendingMatches > 0 && (
          <Link to="/admin/identifier" viewTransition className={styles.pending}>
            {t.manage.libraries.toIdentify(lib.pendingMatches)}
          </Link>
        )}
      </div>
    </div>
  )
}

function LibraryCard({ lib, order, live, onChange }: { lib: Library; order: number; live?: LiveInfo; onChange?: () => void }) {
  const [queued, setQueued] = useState(false)
  const [manage, setManage] = useState(false)
  const [force, setForce] = useState(false)
  // The full scan confirms disappearances: said, then asked, before it runs.
  const [confirmFull, setConfirmFull] = useState(false)
  const [error, setError] = useState('')
  const scanning = live ? !!live.running : !!lib.scan

  // Scans go to the server's queue; the card follows the job by events.
  const scan = (kind: 'incremental' | 'full', withForce = false) => {
    if (!live) return setQueued(true)
    setError('')
    librariesApi
      .scan(lib.id, kind, withForce)
      .then(() => {
        setForce(false)
        onChange?.()
      })
      .catch((e) => setError(errorText(e, 'libraries')))
  }
  const unavailable = lib.sources.some((s) => s.state === 'unavailable')
  const denied = lib.sources.some((s) => s.state === 'permission_denied')
  const phaseIndex = lib.scan ? phases.findIndex((p) => p === lib.scan!.phase) : -1
  const tl = t.manage.libraries

  return (
    <article className={styles.card} style={{ '--i': order } as CSSProperties}>
      <Banner lib={lib} real={live?.api} />

      <div className={styles.body}>
        <dl className={styles.stats}>
          <div>
            <dt>{tl.items}</dt>
            <dd>
              <CountUp value={lib.itemCount} />
            </dd>
          </div>
          <div>
            <dt>{tl.files}</dt>
            <dd className="tabular">{formatNumber(lib.fileCount)}</dd>
          </div>
          <div>
            <dt>{tl.size}</dt>
            <dd className="tabular">{formatBytes(lib.sizeBytes)}</dd>
          </div>
        </dl>

        {live ? (
          live.running ? (
            <div className={styles.scan}>
              <div className={styles.scanBar}>
                <span style={{ transform: `scaleX(${live.running.progress ?? 0.04})` }} />
              </div>
              <p className={styles.scanText}>
                <RefreshCw size={13} className={styles.spin} aria-hidden="true" />
                {live.running.state === 'running' ? tl.running(jobLabel(live.running).short) : tl.queued}
                {live.running.state === 'running' && live.running.progress != null && <span className="tabular">{t.manage.percent(Math.round(live.running.progress * 100))}</span>}
              </p>
            </div>
          ) : (
            <p className={styles.lastScan}>
              {live.analysis && (
                <span className={styles.analysis}>
                  <RefreshCw size={12} className={styles.spin} aria-hidden="true" />
                  {tl.analysis}
                  {live.analysis.state === 'running' && live.analysis.progress != null ? ` · ${t.manage.percent(Math.round(live.analysis.progress * 100))}` : tl.analysisWaiting}
                </span>
              )}
              {tl.lastScan(lib.lastScan)}
              {live.scheduled && (
                <>
                  {' · '}
                  {(live.scheduled.state === 'retry_wait' ? tl.retryAt : tl.nextAt)(formatTime(live.scheduled.run_at))}
                </>
              )}
            </p>
          )
        ) : lib.scan ? (
          <div className={styles.scan}>
            <ol className={styles.steps}>
              {phases.map((p, i) => (
                <li key={p} data-state={i < phaseIndex ? 'done' : i === phaseIndex ? 'current' : 'todo'}>
                  <span className={styles.stepMark} aria-hidden="true">
                    {i < phaseIndex ? <Check size={11} strokeWidth={3} /> : i + 1}
                  </span>
                  {tl.phases[p]}
                </li>
              ))}
            </ol>
            <div className={styles.scanBar}>
              <span style={{ transform: `scaleX(${lib.scan.progress})` }} />
            </div>
            <p className={styles.scanText}>
              <RefreshCw size={13} className={styles.spin} aria-hidden="true" />
              {`${tl.scanning} · `}
              <span className="tabular">{t.manage.percent(Math.round(lib.scan.progress * 100))}</span>
            </p>
          </div>
        ) : (
          <p className={styles.lastScan}>{tl.lastScan(lib.lastScan)}</p>
        )}

        <ul className={styles.sources} aria-label={tl.sources}>
          {lib.sources.map((s) => (
            <li key={s.id} className={styles.source} data-state={s.state}>
              <HardDrive size={15} className={styles.sourceIcon} aria-hidden="true" />
              <code className={styles.path} title={s.path}>
                {s.path}
              </code>
              <CopyButton text={s.path} />
              <span className={styles.seen} title={s.hint}>
                {s.lastSeen}
              </span>
              <SourceStatePill state={s.state} />
            </li>
          ))}
        </ul>

        {unavailable && (
          <p className={`${styles.notice} ${styles.noticeWarn}`}>
            {tl.offline}
          </p>
        )}
        {live?.aborted.map(({ job, path }) => (
          <div key={job.id} className={`${styles.notice} ${styles.noticeWarn}`}>
            <p>
              <b>{tl.aborted}</b> ({path}). {scanAbort[job.error!.code]}
            </p>
            {(job.error!.code === 'mass_disappearance' || job.error!.code === 'empty_root') &&
              (force ? (
                <span className={styles.inlineConfirm}>
                  {job.error!.code === 'empty_root' ? tl.reallyEmpty : ''}
                  {tl.forceExplain}
                  <ConfirmActions
                    className={styles.inlineConfirm}
                    confirm={tl.force}
                    onConfirm={() => scan('full', true)}
                    onCancel={() => setForce(false)}
                    back={() => document.getElementById(`force-${lib.id}`)}
                  />
                </span>
              ) : (
                <Button id={`force-${lib.id}`} size="sm" variant="ghost" onClick={() => setForce(true)}>
                  {tl.forceAsk}
                </Button>
              ))}
          </div>
        ))}
        {error && <p className={`${styles.notice} ${styles.noticeDanger}`}>{error}</p>}
        {denied && (
          <p className={`${styles.notice} ${styles.noticeDanger}`}>
            {tl.denied}
          </p>
        )}

        <footer className={styles.actions}>
          <Button
            variant="subtle"
            size="sm"
            disabled={scanning}
            onClick={() => scan('incremental')}
            icon={queued ? <Check size={14} /> : <RefreshCw size={14} />}
          >
            {queued ? tl.scanQueued : tl.scan}
          </Button>
          <Button id={`full-${lib.id}`} variant="ghost" size="sm" disabled={scanning} onClick={() => setConfirmFull(true)} aria-expanded={confirmFull}>
            {tl.fullScan}
          </Button>
          <Button variant="ghost" size="sm" icon={<Settings2 size={14} />} onClick={() => live && setManage((m) => !m)} aria-expanded={manage}>
            {tl.manage}
          </Button>
        </footer>
        {confirmFull && (
          <div className={`${styles.notice} ${unavailable || denied ? styles.noticeWarn : styles.noticeAsk}`} role="group" aria-label={tl.fullScan}>
            <p>
              {tl.fullScanExplain}
              {(unavailable || denied) && <b> {tl.fullScanOffline(lib.sources.filter((s) => s.state !== 'online').length)}</b>}
            </p>
            <ConfirmActions
              className={styles.inlineConfirm}
              confirm={tl.fullScanGo}
              onConfirm={() => {
                setConfirmFull(false)
                scan('full')
              }}
              onCancel={() => setConfirmFull(false)}
              back={() => document.getElementById(`full-${lib.id}`)}
            />
          </div>
        )}
        {manage && live && onChange && <Manage live={live} onChange={onChange} />}
      </div>
    </article>
  )
}

/** The four kinds, offered when the server has no library yet; text in t.manage.libraries.firstKinds. */
const firstKinds: { id: KindId; icon: LucideIcon; hue: string }[] = [
  { id: 'movies', icon: Clapperboard, hue: '#ff5a5f' },
  { id: 'series', icon: Tv, hue: '#7c8cff' },
  { id: 'music', icon: Music, hue: '#d66bc4' },
  { id: 'books', icon: BookOpen, hue: 'var(--hue-books)' },
  { id: 'personal', icon: Video, hue: '#2fca7d' },
]

/**
 * The metadata sources: MusicBrainz for music, and TMDB only where it has something to say. Built in (ADR 0074), it has
 * nothing to set: its panel shows when it is off (turned off before) or in trouble, or on a build without the project's key.
 */
function MetadataSources() {
  const snap = useResource(metadataSourcesResource)
  const tf = t.server.features
  const box = useRef<HTMLElement>(null)
  const ready = !!snap.data?.length
  // Reached from the console's search: brought into view once drawn.
  useEffect(() => {
    if (ready && location.hash === `#${SOURCES_ANCHOR}`) box.current?.scrollIntoView({ block: 'start' })
  }, [ready])
  if (!snap.data?.length) return null
  return (
    <section className={styles.sources} id={SOURCES_ANCHOR} ref={box} aria-labelledby="metadata-sources">
      <header className={styles.sourcesHead}>
        <h2 id="metadata-sources">{tf.metadataTitle}</h2>
        <p>{tf.metadataHint}</p>
      </header>
      <div className={styles.sourcesGrid}>
        {snap.data.filter((f) => !quietTmdb(f)).map((f) => {
          const look = sourceLook[f.id] ?? { icon: Database, hue: 'var(--hue-tmdb)' }
          return <FeaturePanel key={f.id} f={f} icon={look.icon} hue={look.hue} onChange={(c) => metadataApi.set(f.id, c)} onPurge={() => metadataApi.purge(f.id)} />
        })}
      </div>
      {snap.data.some((f) => f.id === tmdbSource) && <TmdbCredit />}
    </section>
  )
}

const tmdbSource = 'metadata.tmdb' // i18n-ignore: source id
const quietTmdb = (f: ServerFeature) => f.id === tmdbSource && f.settings.length === 0 && f.state === 'enabled'
// i18n-ignore: source ids
const sourceLook: Record<string, { icon: LucideIcon; hue: string }> = { 'metadata.tmdb': { icon: Clapperboard, hue: 'var(--hue-tmdb)' }, 'metadata.musicbrainz': { icon: Disc3, hue: 'var(--hue-musicbrainz)' } }

export function LibrariesPage() {
  const demo = useLiveLibraries()
  const server = useServerLibraries()
  // Signed in to a server: its libraries, never the demo's, even while they load.
  const onServer = useOnServer()
  const loading = onServer && !server.libraries
  const [adding, setAdding] = useState<boolean | KindId>(false)
  const cards = server.libraries ? server.libraries.map((l) => toCard(l, server.scans)) : demo.map((lib) => ({ lib, live: undefined }))
  const libraries = cards.map((c) => c.lib)
  const items = libraries.reduce((a, l) => a + l.itemCount, 0)
  const size = libraries.reduce((a, l) => a + l.sizeBytes, 0)
  const sources = libraries.flatMap((l) => l.sources)
  const online = sources.filter((s) => s.state === 'online').length
  const tl = t.manage.libraries

  return (
    <>
      <PageHeader
        title={tl.title}
        description={libraries.length ? tl.summary(items, formatNumber(items), formatBytes(size), online, sources.length) : tl.description}
        actions={
          <>
            <Link to="/admin/migration" className={buttonClass('ghost', 'md')}>
              {t.migration.title}
            </Link>
            <Button icon={<FolderPlus size={16} />} onClick={() => setAdding(true)} disabled={!server.libraries}>
              {tl.add}
            </Button>
          </>
        }
      />
      {loading ? (
        <div className={styles.grid} aria-busy="true" aria-label={t.common.loading}>
          {[0, 1].map((i) => (
            <Skeleton key={i} shape="card" width="100%" height={300} />
          ))}
        </div>
      ) : server.libraries && libraries.length === 0 ? (
        <section className={styles.first} aria-labelledby="first-lib">
          <span className={styles.firstGlow} aria-hidden="true" />
          <h2 id="first-lib">{tl.firstTitle}</h2>
          <p>{tl.firstText}</p>
          <div className={styles.firstKinds}>
            {firstKinds.map((k, i) => (
              <button key={k.id} className={styles.firstKind} style={{ '--hue': k.hue, '--i': i } as CSSProperties} onClick={() => setAdding(k.id)}>
                <span className={styles.firstIcon} aria-hidden="true">
                  <k.icon size={26} strokeWidth={1.6} />
                </span>
                <b>{tl.firstKinds[k.id].label}</b>
                <small>{tl.firstKinds[k.id].text}</small>
                <span className={styles.firstGo}>
                  {tl.chooseFolder} <ArrowRight size={14} aria-hidden="true" />
                </span>
              </button>
            ))}
          </div>
        </section>
      ) : (
      <div className={styles.grid}>
        {cards.map(({ lib, live }, i) => (
          <LibraryCard key={lib.id} lib={lib} order={i} live={live} onChange={server.reload} />
        ))}
        <button className={styles.add} style={{ '--i': libraries.length } as CSSProperties} onClick={() => server.libraries && setAdding(true)} disabled={!server.libraries} title={server.libraries ? undefined : tl.demo}>
          <span className={styles.addIcon} aria-hidden="true">
            <FolderPlus size={22} strokeWidth={1.6} />
          </span>
          <span className={styles.addTitle}>{tl.add}</span>
          <span className={styles.addText}>{tl.addText}</span>
        </button>
      </div>
      )}
      <MetadataSources />
      {adding && (
        <LibraryWizard
          kind={adding === true ? undefined : adding}
          onClose={() => setAdding(false)}
          onDone={() => {
            setAdding(false)
            server.reload()
          }}
        />
      )}
    </>
  )
}
