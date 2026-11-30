import { ArrowRight, Check, Info, Play, Plus } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Photo } from '../../components/Photo'
import { languages, versionsOf } from '../../lib/titleInfo'
import { playerPath } from '../../lib/routes'
import type { TitleDetail } from '../../data/titles'
import { useMyList } from '../../lib/account'
import { mediaSrc } from '../../lib/media'
import { chaptersFor, fmtTime, plan, serverChapters, toSeconds } from '../player/playback'
import { sheetsAround, spriteStyle, useSheet } from '../player/seekPreview'
import { planOf, usePlanPreview } from '../player/serverPlayback'
import { artFor, previewFrame, tintFor, toPoster } from '../../lib/library'
import type { ApiCredit, ApiPreviews, ServerTitleDetail } from '../../lib/library'
import { browseQuery, browseResource, collectionResource } from '../../api/resources/catalog'
import { Shelf } from '../../components/Shelf'
import { PosterCard } from '../../components/PosterCard'
import { useResource } from '../../api/store'
import { initials, personPath, sagaPath } from '../credits/paths'
// `t` is the title in these components: the dictionary goes by another name here.
import { t as i18n } from '../../i18n'
import { AspectFrame, RangeBand, Speakers, ratioLabel, ratioOf } from './fidelity'
import styles from './TitlePage.module.css'
import credits from './Credits.module.css'

/** Compact bar that docks at the top once the hero has scrolled away. */
export function StickyBar({ t, playTo, playLabel }: { t: TitleDetail; playTo: string; playLabel: string }) {
  const [shown, setShown] = useState(false)
  const list = useMyList()
  useEffect(() => {
    // Once the hero (and its own play button) has gone under the top edge.
    const on = () => {
      const hero = document.querySelector('[data-title-hero]')
      const end = hero ? hero.getBoundingClientRect().bottom : window.innerHeight * 0.45 - window.scrollY
      setShown(end < 140)
    }
    on()
    window.addEventListener('scroll', on, { passive: true })
    return () => window.removeEventListener('scroll', on)
  }, [])
  const listed = list.has(t.id)
  return (
    <div className={styles.sticky} data-shown={shown || undefined} aria-hidden={!shown}>
      {t.logo ? (
        <img {...mediaSrc(t.logo, 'logo')} sizes="180px" alt="" className={styles.stickyLogo} />
      ) : (
        <span className={styles.stickyTitle}>{t.title}</span>
      )}
      <span className={styles.stickyMeta}>
        {t.year} · {t.extent}
      </span>
      <div className={styles.stickyActions}>
        <button className={styles.stickyGhost} onClick={() => list.toggle(t.id)} tabIndex={shown ? 0 : -1}>
          {listed ? <Check size={16} aria-hidden="true" /> : <Plus size={16} aria-hidden="true" />}
          {listed ? i18n.title.sticky.listed : i18n.title.sticky.list}
        </button>
        <Link to={playTo} className={styles.stickyPlay} tabIndex={shown ? 0 : -1}>
          <Play size={15} fill="currentColor" strokeWidth={0} aria-hidden="true" />
          {playLabel}
        </Link>
      </div>
    </div>
  )
}

/** Series: how far the viewer is, and the next episode, large. */
export function Progress({ t }: { t: TitleDetail }) {
  const eps = t.seasons!.flatMap((s) => s.episodes.map((e) => ({ s: s.n, e })))
  const seen = eps.filter((x) => x.e.progress === 1).length
  const next = eps.find((x) => x.e.progress === undefined || x.e.progress < 1)
  const ratio = seen / eps.length
  const r = 44
  const c = 2 * Math.PI * r
  // Nothing watched yet, nothing started: the series' size and its first episode, not a 0 %.
  const fresh = seen === 0 && !eps.some((x) => x.e.progress !== undefined)
  return (
    <section className={styles.progressCard} data-fresh={fresh || undefined} aria-label={fresh ? i18n.title.progress.notStarted : i18n.title.progress.title}>
      {fresh ? (
        <div className={styles.progressText}>
          <p className={styles.kicker}>{i18n.title.progress.notStarted}</p>
          <p className={styles.progressBig}>{i18n.title.progress.size(eps.length, t.seasons!.length)}</p>
        </div>
      ) : (
      <>
      <div className={styles.ring}>
        <svg viewBox="0 0 100 100" aria-hidden="true">
          <circle cx="50" cy="50" r={r} className={styles.ringTrack} />
          <circle cx="50" cy="50" r={r} className={styles.ringFill} strokeDasharray={c} strokeDashoffset={c * (1 - ratio)} />
        </svg>
        <span className={styles.ringText}>
          <b className="tabular">{Math.round(ratio * 100)}</b>
          <small>%</small>
        </span>
      </div>
      <div className={styles.progressText}>
        <p className={styles.kicker}>{i18n.title.progress.title}</p>
        <p className={styles.progressBig}>
          {i18n.title.progress.seen(seen, eps.length)}
        </p>
        <p className={styles.progressSub}>
          {i18n.title.progress.seasons(t.seasons!.length, t.seasons!.filter((s) => s.episodes.every((e) => e.progress === 1)).length)}
        </p>
      </div>
      </>
      )}
      {next && (
        <Link to={playerPath(t.id, next.s, next.e.n)} className={styles.nextCard} style={{ '--fx': `${Math.round(next.e.focusX * 100)}%` } as CSSProperties}>
          <span className={styles.nextArt}>
            <Photo name={t.backdrop} kind={t.backdropKind ?? 'backdrop'} sizes="360px" fallback={t.artwork} focusX={next.e.focusX} focusY={0.3} className={styles.fill} />
          </span>
          <span className={styles.nextShade} />
          <span className={styles.nextBody}>
            <span className={styles.nextKicker}>{next.e.progress ? i18n.title.progress.resume : fresh ? i18n.title.progress.start : i18n.title.progress.upNext}</span>
            <span className={styles.nextTitle}>
              {i18n.title.progress.episode(next.s, next.e.n, next.e.title)}
            </span>
          </span>
          <span className={styles.nextPlay} aria-hidden="true">
            <Play size={18} fill="currentColor" strokeWidth={0} />
          </span>
          {next.e.progress !== undefined && (
            <span className={styles.nextBar}>
              <span style={{ transform: `scaleX(${next.e.progress})` }} />
            </span>
          )}
        </Link>
      )}
    </section>
  )
}

/** Technical sheet as tiles, and how this browser will play the file (same engine as the player). */
export function TechSheet({ t: title }: { t: TitleDetail }) {
  const versions = versionsOf(title)
  // A series has no file of its own: its episodes carry them.
  if (versions.length === 0) return null
  return <TechSheetOf title={title} versions={versions} />
}

function TechSheetOf({ title, versions }: { title: TitleDetail; versions: ReturnType<typeof versionsOf> }) {
  const [vid, setVid] = useState(versions[0].id)
  const version = versions.find((x) => x.id === vid) ?? versions[0]
  const t = { ...title, file: version.file }
  const v = t.file.video
  const height = Number(v.match(/^(\d+)p/)?.[1] ?? 0)
  const res = height >= 2000 ? '4K' : height ? `${height}p` : '—'
  // i18n-ignore: technical names
  const hdr = v.includes('Dolby Vision') ? 'Dolby Vision' : v.includes('HDR10') ? 'HDR10' : 'SDR'
  // The sound the file can give at best, among all its audio tracks (the header's badges say the same).
  const rank = (a: string) => (a.includes('Atmos') ? 3 : a.includes('7.1') ? 2 : a.includes('5.1') ? 1 : 0) // i18n-ignore: technical names
  const main = [...t.file.audio].sort((a, b) => rank(b) - rank(a))[0] ?? ''
  const sound = rank(main) === 0 ? i18n.title.tech.stereo : ['', '5.1', '7.1', 'Atmos'][rank(main)] // i18n-ignore: technical names
  const { audio, subs } = languages(t)
  // On a server, the forecast comes from its decision engine; the demo computes its own.
  const server = 'server' in title ? (title as ServerTitleDetail) : null
  const preview = usePlanPreview(server ? title.id : undefined, server ? version.id : undefined)
  const sv = server?.server.versions.find((x) => x.id === version.id)
  const p = server ? (preview ? planOf(preview, sv?.video?.[0], sv?.audio?.[0]) : null) : plan(t, 0, 'original')
  const ratio = ratioOf(t.file.dimensions)
  const tiles: { label: string; value: string; detail: string; art?: ReactNode }[] = [
    {
      label: i18n.title.tech.image,
      value: res,
      detail: [t.file.dimensions, ratio ? ratioLabel(ratio) : '', v.split(' · ')[1]].filter(Boolean).join(' · '),
      art: ratio ? <AspectFrame ratio={ratio} /> : undefined,
    },
    { label: i18n.title.tech.dynamic, value: hdr, detail: hdr === 'SDR' ? i18n.title.tech.standardRange : i18n.title.tech.highRange, art: <RangeBand high={hdr !== 'SDR'} /> },
    { label: i18n.title.tech.sound, value: sound, detail: main.split(' · ').reverse().join(' · '), art: main ? <Speakers layout={rank(main) as 0 | 1 | 2 | 3} /> : undefined },
    { label: i18n.title.tech.languages, value: `${audio.length}`, detail: audio.join(', ') },
    { label: i18n.title.tech.subtitles, value: `${subs.length}`, detail: subs.join(', ') },
    { label: i18n.title.tech.file, value: t.file.size, detail: t.file.container },
  ]
  return (
    <section className={styles.tech} aria-labelledby="tech-title">
      <header className={styles.sectionHead}>
        <h2 id="tech-title">{i18n.title.tech.title}</h2>
        <span className={styles.sectionNote}>{i18n.title.tech.note}</span>
        {versions.length > 1 && (
          <div className={styles.versions} role="tablist" aria-label={i18n.title.tech.versions}>
            {versions.map((x) => (
              <button key={x.id} role="tab" aria-selected={x.id === vid} className={styles.version} onClick={() => setVid(x.id)}>
                {x.label}
                <small>{x.file.size}</small>
              </button>
            ))}
          </div>
        )}
      </header>
      <div className={styles.techGrid} key={vid}>
        <ul className={styles.tiles}>
          {tiles.map((x, i) => (
            <li key={x.label} className={styles.tile} style={{ '--i': i } as CSSProperties}>
              {x.art}
              <span className={styles.tileLabel}>{x.label}</span>
              <span className={styles.tileValue}>{x.value}</span>
              <span className={styles.tileDetail}>{x.detail}</span>
            </li>
          ))}
        </ul>
        {p && (
        <div className={styles.here} data-mode={preview?.playable_now === false ? 'blocked' : p.mode}>
          <p className={styles.hereKicker}>
            <Info size={14} aria-hidden="true" /> {i18n.title.tech.forecast}
          </p>
          <p className={styles.hereMode}>{preview?.playable_now === false ? i18n.title.tech.impossible : p.label}</p>
          <ul className={styles.hereReasons}>
            {p.reasons.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
          <p className={styles.hereFoot}>
            {p.bitrate} · {i18n.title.tech.forecastNote}
          </p>
        </div>
        )}
      </div>
    </section>
  )
}

const hueOf = (name: string) => {
  let h = 0
  for (const ch of name) h = (h * 31 + ch.charCodeAt(0)) % 360
  return `oklch(0.7 0.11 ${h})`
}

/** The people behind and in front of the camera. */
export function Cast({ t }: { t: TitleDetail }) {
  const people = t.credits.flatMap((c) => c.names.map((n) => ({ name: n, role: c.role })))
  if (!people.length) return null
  return (
    <section aria-labelledby="cast-title">
      <header className={styles.sectionHead}>
        <h2 id="cast-title">{i18n.title.cast}</h2>
      </header>
      <ul className={styles.cast}>
        {people.map((p, i) => (
          <li key={p.name} className={styles.person} style={{ '--i': i, '--c': hueOf(p.name) } as CSSProperties}>
            <span className={styles.personMark} aria-hidden="true">
              {p.name
                .split(' ')
                .map((w) => w[0])
                .slice(0, 2)
                .join('')}
            </span>
            <span className={styles.personName}>{p.name}</span>
            <span className={styles.personRole}>{p.role}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Frames from the title's art, as a strip that scrolls sideways. */
export function Gallery({ t }: { t: TitleDetail }) {
  if (!t.backdrop) return null
  const frames = [0.15, 0.4, 0.65, 0.9, 0.3]
  return (
    <section aria-labelledby="gallery-title">
      <header className={styles.sectionHead}>
        <h2 id="gallery-title">{i18n.title.gallery}</h2>
      </header>
      <div className={styles.gallery}>
        {frames.map((fx, i) => (
          <span key={fx} className={styles.frame} data-wide={i === 0 || undefined} style={{ '--fx': `${fx * 100}%`, '--i': i } as CSSProperties}>
            <span className={styles.frameZoom}>
              {/* i18n-ignore: CSS */}
              <Photo name={t.backdrop} kind={t.backdropKind ?? 'backdrop'} sizes="(min-width: 1600px) 640px, 40vw" fallback={t.artwork} focusX={fx} focusY={0.3} className={styles.fill} />
            </span>
          </span>
        ))}
      </div>
    </section>
  )
}

/** Films: chapter frames along the running time; each one starts playback there. */
export function Chapters({ t }: { t: TitleDetail }) {
  if (!t.backdrop) return null
  const duration = toSeconds(t.extent) || 7200
  const chapters = chaptersFor(duration, false)
  return (
    <section aria-labelledby="chapters-title">
      <header className={styles.sectionHead}>
        <h2 id="chapters-title">{i18n.title.chapters.title}</h2>
        <span className={styles.sectionNote}>{i18n.title.chapters.note}</span>
      </header>
      <ol className={styles.chapters}>
        {chapters.map((c, i) => {
          const fx = (i + 0.5) / chapters.length
          return (
            <li key={c.start} style={{ '--i': i, '--fx': `${Math.round(fx * 100)}%` } as CSSProperties}>
              <Link to={`${playerPath(t.id)}?t=${Math.round(c.start)}`} className={styles.chapter}>
                <span className={styles.chapterArt}>
                  <span className={styles.chapterZoom}>
                    <Photo name={t.backdrop} kind={t.backdropKind ?? 'backdrop'} sizes="280px" fallback={t.artwork} focusX={fx} focusY={0.3} className={styles.fill} />
                  </span>
                  <span className={styles.chapterTime}>{fmtTime(c.start)}</span>
                  <span className={styles.chapterPlay} aria-hidden="true">
                    <Play size={14} fill="currentColor" strokeWidth={0} />
                  </span>
                </span>
                <span className={styles.chapterName}>{c.name}</span>
              </Link>
            </li>
          )
        })}
      </ol>
    </section>
  )
}

/** One frame of the server's seek-bar images, drawn once its sheet is loaded (nothing until then). */
function ChapterFrame({ previews, ms }: { previews: ApiPreviews; ms: number }) {
  const around = sheetsAround(previews, ms)
  const sheet = useSheet(around.sheet, undefined)
  if (!sheet) return null
  const frame = previewFrame(previews, ms)
  return <span className={styles.chapterFrame} style={{ '--ar': frame.width / frame.height, ...spriteStyle(frame, sheet.width, sheet.height) } as CSSProperties} />
}

/**
 * A server film's chapters as a map of its running time: one segment per
 * chapter, as long as it lasts, each starting playback there. Its name, its
 * time and (when the library makes them) its frame rise over it on hover or
 * focus; where this account stopped is marked on the line.
 */
export function ChapterMap({ t }: { t: ServerTitleDetail }) {
  const v = t.server.versions[0]
  const duration = (v?.technical?.duration_ms ?? 0) / 1000
  const chapters = duration ? serverChapters(v?.chapters, duration) : []
  if (chapters.length < 2) return null
  const previews = v?.previews?.frames ? v.previews : null
  const at = t.server.resumeMs / 1000 / duration
  return (
    <section aria-labelledby="chapters-title">
      <header className={styles.sectionHead}>
        <h2 id="chapters-title">{i18n.title.chapters.title}</h2>
        <span className={styles.sectionNote}>{i18n.title.chapters.note}</span>
      </header>
      <div className={styles.chapterMap}>
        <ol className={styles.chapterLine}>
          {chapters.map((c, i) => (
            <li key={c.start} style={{ '--w': c.end - c.start, '--i': Math.min(i, 24) } as CSSProperties}>
              <Link to={`${playerPath(t.id)}?t=${Math.round(c.start)}`} className={styles.chapterSeg} aria-label={i18n.title.chapters.at(c.name, fmtTime(c.start))}>
                <span className={styles.chapterBar} />
                <span className={styles.chapterTip} aria-hidden="true">
                  {previews && <ChapterFrame previews={previews} ms={(c.start + Math.min(30, (c.end - c.start) / 2)) * 1000} />}
                  <span className={styles.chapterTipName}>{c.name}</span>
                  <span className={styles.chapterTipTime}>{fmtTime(c.start)}</span>
                </span>
              </Link>
            </li>
          ))}
        </ol>
        {at > 0 && at < 1 && <span className={styles.chapterHere} style={{ '--at': at } as CSSProperties} aria-hidden="true" />}
        <div className={styles.chapterEnds} aria-hidden="true">
          <span>{fmtTime(0)}</span>
          <span>{fmtTime(duration)}</span>
        </div>
      </div>
    </section>
  )
}

/** The end of a server title's page: others of its first genre in the libraries, when there are some. */
export function SameGenre({ t }: { t: TitleDetail }) {
  const genre = t.genres[0]
  const page = useResource(browseResource, browseQuery({ kind: t.kind === 'series' ? 'series' : 'movie', genre: genre ?? null }))
  const items = genre ? (page.data?.items ?? []).filter((it) => it.id !== t.id).slice(0, 14) : []
  if (!items.length) return null
  return (
    <Shelf title={i18n.title.sameGenre(genre!)} to={`/${t.kind === 'series' ? 'series' : 'films'}?genre=${encodeURIComponent(genre!)}`} columns={7} minItemWidth={140}>
      {items.map((it) => (
        // i18n-ignore: CSS
        <PosterCard key={it.id} item={toPoster(it)} sizes="(min-width: 1400px) 220px, 16vw" />
      ))}
    </Shelf>
  )
}

type MakerRole = Exclude<ApiCredit['role'], 'actor'>
const makerOrder: MakerRole[] = ['creator', 'director', 'writer']

/**
 * The makers as lines: one per set of roles, so a person who directs and
 * writes shows once, under « Réalisation et scénario », not twice.
 */
function makerLines(people: ApiCredit[]) {
  const byPerson = new Map<string, { id: string; name: string; roles: Set<MakerRole> }>()
  for (const p of people) {
    if (p.role === 'actor') continue
    const known = byPerson.get(p.person_id) ?? { id: p.person_id, name: p.name, roles: new Set<MakerRole>() }
    known.roles.add(p.role)
    byPerson.set(p.person_id, known)
  }
  const lines = new Map<string, { roles: MakerRole[]; people: { id: string; name: string }[] }>()
  for (const p of byPerson.values()) {
    const roles = makerOrder.filter((r) => p.roles.has(r))
    const key = roles.join('+')
    const line = lines.get(key) ?? { roles, people: [] }
    line.people.push({ id: p.id, name: p.name })
    lines.set(key, line)
  }
  // In the server's order of roles (creators, directors, writers); a shared line before the single one.
  const rank = (r: MakerRole[]) => makerOrder.indexOf(r[0]) * 10 - r.length
  return [...lines.values()].sort((a, b) => rank(a.roles) - rank(b.roles))
}

/** The actors in the server's order, once each (two parts of one person share a portrait). */
function actorsOf(people: ApiCredit[]) {
  const byPerson = new Map<string, { id: string; name: string; photo: string | null; characters: string[] }>()
  for (const p of people) {
    if (p.role !== 'actor') continue
    const known = byPerson.get(p.person_id) ?? { id: p.person_id, name: p.name, photo: p.photo_url, characters: [] }
    if (p.character && !known.characters.includes(p.character)) known.characters.push(p.character)
    known.photo ??= p.photo_url
    byPerson.set(p.person_id, known)
  }
  return [...byPerson.values()]
}

/** A server title's people: the makers as lines of names, then the actors as portraits. Nothing when the server has none. */
export function Credits({ people }: { people: ApiCredit[] }) {
  const lines = useMemo(() => makerLines(people), [people])
  const actors = useMemo(() => actorsOf(people), [people])
  if (!lines.length && !actors.length) return null
  return (
    <section aria-labelledby="credits-title">
      <header className={styles.sectionHead}>
        <h2 id="credits-title">{i18n.title.credits.title}</h2>
      </header>
      {lines.length > 0 && (
        <dl className={credits.makers} aria-label={i18n.title.credits.makersLabel}>
          {lines.map((l) => (
            <div key={l.roles.join('+')} className={credits.line}>
              <dt>{i18n.title.credits.makers(l.roles)}</dt>
              <dd>
                <ul className={credits.names}>
                  {l.people.map((p) => (
                    <li key={p.id}>
                      <Link to={personPath(p.id)} viewTransition className={credits.name}>
                        {p.name}
                      </Link>
                    </li>
                  ))}
                </ul>
              </dd>
            </div>
          ))}
        </dl>
      )}
      {actors.length > 0 && (
        <ul className={credits.cast} aria-label={i18n.title.credits.actors}>
          {actors.map((a, i) => {
            const character = a.characters.join(' / ')
            return (
              <li key={a.id} className={credits.castItem} style={{ '--i': Math.min(i, 10) } as CSSProperties}>
                <Link to={personPath(a.id)} viewTransition className={credits.actor} aria-label={i18n.title.credits.actor(a.name, character || undefined)}>
                  <span className={credits.portrait}>
                    <Photo name={a.photo ?? undefined} kind="poster" sizes="136px" fallback={artFor(a.id)} tint={tintFor(a.id)} absent="veil" focusY={0.2} className={credits.photo} />
                    {!a.photo && (
                      <span className={credits.initials} aria-hidden="true">
                        {initials(a.name)}
                      </span>
                    )}
                  </span>
                  <span className={credits.actorName}>{a.name}</span>
                  {character && <span className={credits.character}>{character}</span>}
                </Link>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

/** The saga a server title belongs to: a card to all its titles. */
export function SagaCard({ saga }: { saga: { id: string; name: string } }) {
  const info = useResource(collectionResource, saga.id).data
  return (
    <Link to={sagaPath(saga.id)} viewTransition className={credits.saga} aria-label={[i18n.title.credits.sagaLink(saga.name), info && info.item_count > 0 ? i18n.title.saga.works(info.item_count) : ''].filter(Boolean).join(', ')}>
      <span className={credits.sagaArt} aria-hidden="true">
        {/* i18n-ignore: CSS */}
        <Photo name={info?.backdrop_url ?? undefined} kind="backdrop" sizes="(min-width: 1300px) 50vw, 90vw" fallback={artFor(saga.id)} focusY={0.3} />
      </span>
      <span className={credits.sagaShade} aria-hidden="true" />
      <span className={credits.sagaBody}>
        <span className={credits.sagaKicker}>{i18n.title.credits.saga}</span>
        <span className={credits.sagaName}>{saga.name}</span>
        {info && info.item_count > 0 && <span className={credits.sagaCount}>{i18n.title.saga.works(info.item_count)}</span>}
      </span>
      <span className={credits.sagaGo} aria-hidden="true">
        <ArrowRight size={18} strokeWidth={2} />
      </span>
    </Link>
  )
}
