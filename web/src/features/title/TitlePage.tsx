import { Check, Clapperboard, ImagePlus, PencilLine, Play, Plus, RotateCcw, Trash2, TriangleAlert, TvMinimalPlay } from 'lucide-react'
import { lazy, Suspense, useState } from 'react'
import type { CSSProperties } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Blank } from '../../components/Blank'
import { Photo } from '../../components/Photo'
import { PosterCard } from '../../components/PosterCard'
import { Shelf } from '../../components/Shelf'
import { Button } from '../../design/primitives/Button'
import { IconButton } from '../../design/primitives/IconButton'
import { TechBadge } from '../../components/ui/TechBadge'
import { getTitle, similarTo } from '../../data/titles'
import { languages } from '../../lib/titleInfo'
import { playerPath } from '../../lib/routes'
import { openPicker } from '../../lib/remote'
import { remoteText } from '../../lib/remoteText'
import { nextUp, resolve } from '../player/playback'
import { useItemSource } from '../../lib/federation'
import { AlsoElsewhere } from '../links/AlsoElsewhere'
import { CopyFromLink } from '../links/CopyFromLink'
import { ShareTitle } from '../links/ShareTitle'
import type { Episode, TitleDetail } from '../../data/titles'
import { useMyList } from '../../lib/account'
import { isServerId, useServerTitle } from '../../lib/library'
import type { ServerTitleDetail } from '../../lib/library'
import { ApiError } from '../../lib/api'
import { describeError, planReason } from '../../api/errors'
import { planOf, usePlanPreview } from '../player/serverPlayback'
import { FidelityLine } from './fidelity'
import { useServerSession } from '../../lib/serverSession'
import { EditTitle } from './EditTitle'
import { EditImages } from './EditImages'
import { DeleteTitle } from './DeleteTitle'
import { AdviseTitle } from './AdviseTitle'
import { usePageTitle } from '../../lib/title'
import { useAmbient } from '../../lib/ambient'
import { mediaSrc } from '../../lib/media'
import { pointerVars } from '../../lib/motion'
import { Segmented } from '../admin/ui'
// `t` is the title in these components: the dictionary goes by another name here.
import { formatLeft, loadConsoleText, t as i18n, typesetTitle } from '../../i18n'
import { NotFoundPage } from '../misc/NotFoundPage'
import { EpisodeSubtitleFinder, SubtitleFinder } from './Subtitles'
import { Cast, ChapterMap, Chapters, Credits, Gallery, Progress, SagaCard, SameGenre, StickyBar, TechSheet } from './sections'
import { Extras, HeroTrailer, TrailerTheater } from './trailer'
import { useSurfaces } from '../surfaces/surfaceList'

const TitleActions = lazy(() => import('../surfaces/Placements').then((m) => ({ default: m.TitleActions })))
const TitleSurfaces = lazy(() => import('../surfaces/Placements').then((m) => ({ default: m.TitleSurfaces })))
// Administrators only: their texts come with the console's, kept out of the first load.
const SubtitleTranslation = lazy(() => Promise.all([import('./SubtitleTranslation'), loadConsoleText()]).then(([m]) => ({ default: m.SubtitleTranslation })))
import { heroArtStyle, heroCopyStyle } from '../../lib/sharedArt'
import { PageLoading } from '../../design/primitives/PageLoading'
import styles from './TitlePage.module.css'

const pointer = pointerVars<HTMLElement>()

/** Catalogue route for a facet: series and films each have their own shelf. */
const facet = (t: TitleDetail, key: 'genre' | 'year', value: string | number) =>
  `/${t.kind === 'series' ? 'series' : 'films'}?${key}=${encodeURIComponent(String(value))}`

/** Why the server will not play this film on this browser (its forecast's reasons). */
function refusalOf(reasons: { code: string }[]): string {
  const code = reasons.some((r) => r.code === 'hdr_tonemap_unavailable') ? 'hdr_tonemap_unavailable' : 'transcoder_unavailable'
  return describeError(new ApiError(503, code, ''), 'playback').text
}

/** The play button's word, the same in the hero and in the bar that follows the scroll. */
function playLabelOf(t: TitleDetail) {
  const next = nextUp(t)
  // The first episode here, which is not always S1 E1 (a series kept from its third season).
  return t.resume ? i18n.title.hero.resume : t.kind === 'series' && next ? i18n.title.hero.playFirst(next.season, next.ep.n) : i18n.title.hero.play
}

function Hero({ t, onTrailer, theaterOpen }: { t: TitleDetail; onTrailer: () => void; theaterOpen: boolean }) {
  // i18n-ignore: placement name
  const actions = useSurfaces('title.action').length
  const navigate = useNavigate()
  const myList = useMyList()
  const listed = myList.has(t.id)
  const next = nextUp(t)
  const started = !!t.resume
  const playLabel = playLabelOf(t)
  // A film on a server: its forecast for this browser says before the click when it cannot be
  // played (HDR it cannot show, no encoder) — the common case on a small server.
  const server = 'server' in t ? (t as ServerTitleDetail) : null
  // A series: the forecast of the episode the button plays.
  const nextEpisode = server && t.kind === 'series' && next ? server.server.episodes[`${next.season}-${next.ep.n}`] : undefined
  const sv = t.kind === 'movie' ? server?.server.versions[0] : undefined
  const preview = usePlanPreview(server ? (t.kind === 'movie' ? t.id : nextEpisode) : undefined, sv?.id)
  const blocked = preview?.playable_now === false ? refusalOf(preview.reasons) : null
  const forecast = preview && !blocked ? planOf(preview, sv?.video?.[0], sv?.audio?.[0]) : null
  // It plays, but the server's processor will not keep up: said before the click.
  const tooSlow = !blocked ? preview?.reasons.find((r) => r.code === 'server_too_slow') : undefined
  // An administrator corrects a server title here (lot F6).
  const session = useServerSession()
  // A title another server shares is its server's to correct or delete (ADR 0050).
  const source = useItemSource(server ? t.id : undefined)
  const canEdit = !!server && session.state === 'signed_in' && session.me.role === 'admin' && !source?.linked
  // « Lire sur… »: what the play button plays, the account it plays with knows its place.
  const sendToTv = () => {
    if (!server) return
    const now = resolve(t)
    const ep = now.episode ? server.server.episodes[`${now.episode.season}-${now.episode.ep.n}`] : undefined
    openPicker(
      ep
        ? { itemId: ep, parentId: t.id, title: t.title, subtitle: now.subtitle, goOn: true }
        : { itemId: t.id, title: t.title },
    )
  }
  const [editing, setEditing] = useState(false)
  const [picking, setPicking] = useState(false)
  // Deleting a film from the disk: an administrator whose password is confirmed (not opened by a quick code).
  const canDelete = canEdit && t.kind === 'movie' && session.state === 'signed_in' && !session.me.admin_password_required
  const [deleting, setDeleting] = useState(false)

  return (
    <section className={styles.hero} data-title-hero data-art={t.backdrop || 'server' in t ? 'backdrop' : 'poster'} aria-labelledby="title-name">
      <div className={styles.ground} style={t.backdrop ? heroArtStyle(t.id) : undefined}>
        {t.backdrop ? (
          <Photo
            name={t.backdrop}
            kind={t.backdropKind ?? 'backdrop'}
            sizes="100vw"
            fallback={t.artwork}
            tint={t.tint}
            focusX={t.focusX}
            focusY={0}
            eager
            className={styles.backdrop}
          />
        ) : (
          'server' in t && (
            // No image from a metadata provider: a plain ground in the title's colour, never a drawn scene.
            <Blank tint={t.tint} icon={null} className={styles.backdrop} />
          )
        )}
        <HeroTrailer t={t} paused={theaterOpen} />
        <span className={styles.scrimLeft} aria-hidden="true" />
        <span className={styles.scrimBottom} aria-hidden="true" />
      </div>

      <div className={styles.copy} style={heroCopyStyle(t.id)}>
        {t.logo ? (
          <>
            <h1 id="title-name" className={styles.srOnly}>
              {t.title}
            </h1>
            <img {...mediaSrc(t.logo, 'logo')} sizes="420px" alt="" className={styles.logo} decoding="async" />
          </>
        ) : (
          <h1 id="title-name" className={styles.name}>
            {typesetTitle(t.title)}
          </h1>
        )}

        <p className={styles.meta}>
          <span className={styles.kind}>{t.kind === 'series' ? i18n.catalog.kinds.series : i18n.catalog.kinds.movie}</span>
          <Link to={facet(t, 'year', t.year)} viewTransition className={styles.facet}>
            {t.year}
          </Link>
          {t.genres.map((g) => (
            <Link key={g} to={facet(t, 'genre', g)} viewTransition className={styles.facet}>
              {g}
            </Link>
          ))}
          <span className={styles.extent}>{t.extent}</span>
        </p>

        <div className={styles.badges}>
          {t.badges.map((b) => (
            <TechBadge key={b} value={b} />
          ))}
        </div>

        {t.arrival && (
          <p className={styles.arrival} role="status">
            {i18n.title.arrival.line(t.arrival.percent)}
            {' · '}
            {t.arrival.paused
              ? i18n.title.arrival.paused
              : t.arrival.watchable_in_s === 0
                ? i18n.title.arrival.now
                : t.arrival.watchable_in_s > 0
                  ? i18n.title.arrival.in(Math.max(1, Math.ceil(t.arrival.watchable_in_s / 60)))
                  : i18n.title.arrival.unknown}
          </p>
        )}

        {t.synopsis && <p className={styles.synopsis}>{t.synopsis}</p>}

        {(languages(t).audio.length > 0 || languages(t).subs.length > 0) && (
          <p className={styles.langs}>
            {languages(t).audio.length > 0 && (
              <span>
                <b>{i18n.title.hero.audio}</b> {languages(t).audio.join(', ')}
              </span>
            )}
            {languages(t).subs.length > 0 && (
              <span>
                <b>{i18n.title.hero.subtitles}</b> {languages(t).subs.join(', ')}
              </span>
            )}
          </p>
        )}

        {forecast && preview && (
          <FidelityLine
            plan={forecast}
            videoKept={preview.mode !== 'transcode' || !preview.reasons.some((r) => r.track === 'video')}
            badges={t.badges}
            details={t.kind === 'movie' ? '#tech-title' : undefined}
          />
        )}

        {blocked && (
          <p id="title-blocked" className={styles.blocked}>
            <TriangleAlert size={16} aria-hidden="true" />
            {blocked}
          </p>
        )}
        {!blocked && server?.server.offlineAt && (
          <p id="title-offline" className={styles.blocked}>
            <TriangleAlert size={16} aria-hidden="true" />
            {i18n.account.links.card.offlineHelp(server.server.offlineAt)}
          </p>
        )}
        {tooSlow && (
          <p id="title-slow" className={styles.blocked}>
            <TriangleAlert size={16} aria-hidden="true" />
            {planReason(tooSlow)}
          </p>
        )}

        <div className={styles.actions}>
          <Button
            size="lg"
            icon={<Play size={20} fill="currentColor" strokeWidth={0} />}
            disabled={!!blocked}
            aria-describedby={blocked ? 'title-blocked' : server?.server.offlineAt ? 'title-offline' : undefined}
            onClick={() => navigate(playerPath(t.id))}
          >
            {playLabel}
          </Button>
          {/* Offered even when this browser cannot play it: a TV often can. */}
          {server && session.state === 'signed_in' && (t.kind === 'movie' || !!nextEpisode || Object.keys(server.server.episodes).length > 0) && (
            <IconButton size="lg" label={remoteText().open} aria-haspopup="dialog" onClick={sendToTv}>
              <TvMinimalPlay size={20} strokeWidth={1.8} aria-hidden="true" />
            </IconButton>
          )}
          {t.trailers.length > 0 && (
            <Button size="lg" variant="secondary" icon={<Clapperboard size={19} strokeWidth={1.8} />} onClick={onTrailer}>
              {i18n.title.trailer.button}
            </Button>
          )}
          {started && (
            <IconButton size="lg" label={i18n.title.hero.fromStart} onClick={() => navigate(playerPath(t.id))}>
              <RotateCcw size={19} strokeWidth={1.9} aria-hidden="true" />
            </IconButton>
          )}
          <IconButton
            size="lg"
            label={listed ? i18n.catalog.card.unlist : i18n.catalog.card.list}
            aria-pressed={listed}
            onClick={() => myList.toggle(t.id)}
            className={styles.listBtn}
            data-on={listed || undefined}
          >
            <span className={styles.listIcon} aria-hidden="true">
              <Plus size={20} strokeWidth={2} />
              <Check size={20} strokeWidth={2.2} />
            </span>
          </IconButton>
          {server && <AdviseTitle id={t.id} name={t.title} />}
          {source?.linked && <CopyFromLink itemId={t.id} source={source} series={t.kind === 'series'} />}
          {source && !source.linked && <ShareTitle itemId={t.id} />}
          {'server' in t && actions > 0 && (
            <Suspense fallback={null}>
              <TitleActions itemId={t.id} />
            </Suspense>
          )}
          {canEdit && (
            <IconButton size="lg" label={i18n.title.edit.title} onClick={() => setEditing(true)}>
              <PencilLine size={19} strokeWidth={1.9} aria-hidden="true" />
            </IconButton>
          )}
          {canEdit && (
            <IconButton size="lg" label={i18n.title.images.title} onClick={() => setPicking(true)}>
              <ImagePlus size={19} strokeWidth={1.9} aria-hidden="true" />
            </IconButton>
          )}
          {canDelete && (
            <IconButton size="lg" label={i18n.title.remove.button} onClick={() => setDeleting(true)}>
              <Trash2 size={19} strokeWidth={1.9} aria-hidden="true" />
            </IconButton>
          )}
        </div>
        {deleting && <DeleteTitle id={t.id} name={t.title} onClose={() => setDeleting(false)} />}
        {picking && <EditImages id={t.id} onClose={() => setPicking(false)} />}
        {editing && <EditTitle id={t.id} kind={t.kind === 'series' ? 'series' : 'movie'} onClose={() => setEditing(false)} />}

        {t.resume && (
          <div className={styles.resume}>
            <span
              className={styles.resumeTrack}
              role="progressbar"
              aria-label={i18n.title.hero.progress}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.round(t.resume.progress * 100)}
            >
              <span style={{ transform: `scaleX(${t.resume.progress})` }} />
            </span>
            <span className={styles.resumeText}>
              {next && t.kind === 'series' ? i18n.title.hero.episode(next.season, next.ep.n, next.ep.title) : t.resume.label}
              {' · '}
              {formatLeft(t.resume.remainingMin)}
            </span>
          </div>
        )}
      </div>

      {/* Poster-only titles: the poster stands in for the missing key art. */}
      {!t.backdrop && t.poster && (
        <div className={styles.posterWrap} style={heroArtStyle(t.id)} {...pointer}>
          <Photo name={t.poster} kind="poster" sizes="340px" fallback={t.artwork} eager className={styles.poster} />
          <span className={styles.posterLight} aria-hidden="true" />
        </div>
      )}
    </section>
  )
}

function EpisodeCard({ t, season, ep, order }: { t: TitleDetail; season: number; ep: Episode; order: number }) {
  const watched = ep.progress === 1
  const current = ep.progress !== undefined && ep.progress < 1
  return (
    <Link
      to={playerPath(t.id, season, ep.n)}
      className={styles.episode}
      data-current={current || undefined}
      style={{ '--i': order, '--fx': `${Math.round(ep.focusX * 100)}%`, '--fy': `${15 + ((ep.n * 29) % 70)}%` } as CSSProperties}
      aria-label={i18n.title.episodes.label(season, ep.n, ep.title, ep.runtime, watched)}
      {...pointer}
    >
      <span className={styles.still}>
        <span className={styles.stillZoom}>
          <Photo name={ep.still ?? t.backdrop} kind={ep.still ? 'still' : (t.backdropKind ?? 'backdrop')} sizes="420px" fallback={t.artwork} focusX={ep.focusX} focusY={0.3} className={styles.stillArt} />
        </span>
        <span className={styles.stillShade} />
        <span className={styles.epNumber}>{ep.n}</span>
        {watched && (
          <span className={styles.seen}>
            <Check size={12} strokeWidth={3} aria-hidden="true" /> {i18n.title.episodes.watched}
          </span>
        )}
        {current && <span className={styles.resumeChip}>{i18n.title.hero.resume}</span>}
        <span className={styles.playDisc} aria-hidden="true">
          <Play size={18} fill="currentColor" strokeWidth={0} />
        </span>
        {ep.progress !== undefined && !watched && (
          <span className={styles.epBar}>
            <span style={{ transform: `scaleX(${ep.progress})` }} />
          </span>
        )}
      </span>
      <span className={styles.epText}>
        <span className={styles.epTitle}>{ep.title}</span>
        <span className={styles.epRuntime}>{ep.runtime}</span>
      </span>
    </Link>
  )
}

function Episodes({ t }: { t: TitleDetail }) {
  const seasons = t.seasons!
  const [season, setSeason] = useState(nextUp(t)?.season ?? 1)
  const current = seasons.find((s) => s.n === season) ?? seasons[0]
  const watched = current.episodes.filter((e) => e.progress === 1).length

  return (
    <section className={styles.section} aria-labelledby="episodes">
      <header className={styles.sectionHead}>
        <h2 id="episodes">{i18n.title.episodes.title}</h2>
        <Segmented
          label={i18n.title.episodes.pickSeason}
          value={String(season)}
          onChange={(v) => setSeason(Number(v))}
          options={seasons.map((s) => ({ id: String(s.n), label: i18n.title.episodes.season(s.n) }))}
        />
        <span className={styles.sectionNote}>
          {watched === current.episodes.length
            ? i18n.title.episodes.seasonDone
            : i18n.title.episodes.seen(watched, current.episodes.length)}
        </span>
      </header>
      <div className={styles.episodes} key={season}>
        {current.episodes.map((e, i) => (
          <EpisodeCard key={e.n} t={t} season={current.n} ep={e} order={Math.min(i, 8)} />
        ))}
      </div>
    </section>
  )
}

function About({ t }: { t: TitleDetail }) {
  const server = 'server' in t ? (t as ServerTitleDetail).server : null
  const rating = server?.ageRating
  return (
    <section className={styles.about} aria-label={i18n.title.about.label}>
      <div className={styles.panel}>
        <h2 className={styles.panelTitle}>{i18n.title.about.title}</h2>
        <dl className={styles.facts}>
          {t.credits.map((c) => (
            <div key={c.role}>
              <dt>{c.role}</dt>
              <dd>{c.names.join(', ')}</dd>
            </div>
          ))}
          {t.genres.length > 0 && (
            <div>
              <dt>{i18n.title.about.genres}</dt>
              <dd className={styles.chips}>
                {t.genres.map((g) => (
                  <Link key={g} to={facet(t, 'genre', g)} viewTransition className={styles.chip}>
                    {g}
                  </Link>
                ))}
              </dd>
            </div>
          )}
          <div>
            <dt>{t.kind === 'series' ? i18n.title.about.firstAired : i18n.title.about.released}</dt>
            <dd>
              <Link to={facet(t, 'year', t.year)} viewTransition className={styles.inlineLink}>
                {t.year}
              </Link>
            </dd>
          </div>
          <div>
            <dt>{t.kind === 'series' ? i18n.title.about.seasons : i18n.title.about.runtime}</dt>
            <dd>{t.extent}</dd>
          </div>
          {server?.originalTitle && (
            <div>
              <dt>{i18n.title.about.originalTitle}</dt>
              <dd lang="">{server.originalTitle}</dd>
            </div>
          )}
          {rating && (
            <div>
              <dt>{i18n.title.about.rating}</dt>
              <dd>{i18n.title.about.ratings[rating]}</dd>
            </div>
          )}
        </dl>
      </div>

    </section>
  )
}

export function TitlePage() {
  const { id = '' } = useParams()
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  // Demo ids resolve at once; server ids (itm_…) come from the catalogue API.
  const server = useServerTitle(id)
  const t = isServerId(id) ? (server.state === 'ok' ? server.title : undefined) : getTitle(id)
  const [theater, setTheater] = useState<number | null>(null)
  // The modules' sections of this page (ADR 0030): their drawing comes only when there are some.
  const surfaces = useSurfaces('title').length
  useAmbient(t?.tint)
  usePageTitle(t?.title)
  // A title a linked server shares: its subtitles are chosen there (ADR 0050).
  const linked = useItemSource(isServerId(id) && t ? t.id : undefined)?.linked ?? false

  if (isServerId(id) && server.state === 'loading') return <PageLoading shape="hero" retitle />
  if (!t) return <NotFoundPage title={i18n.title.missing.title} text={server.state === 'missing' ? server.reason : i18n.title.missing.text} />

  // A server title shows only what the server knows: no drawn chapters, crops or look-alikes.
  const real = 'server' in t
  const serverInfo = real ? (t as ServerTitleDetail).server : null
  const similar = real ? [] : similarTo(t)

  return (
    <div className={styles.page} style={{ '--ambient': t.tint } as CSSProperties} key={t.id}>
      <Hero t={t} onTrailer={() => setTheater(0)} theaterOpen={theater !== null} />
      <StickyBar t={t} playTo={playerPath(t.id)} playLabel={playLabelOf(t)} />
      <div className={styles.below}>
        {real && <AlsoElsewhere itemId={t.id} also={(t as ServerTitleDetail).server.also} card={(t as ServerTitleDetail).server.card} />}
        {t.seasons && <Progress t={t} />}
        {t.seasons && <Episodes t={t} />}
        {!t.seasons && !real && <Chapters t={t} />}
        {!t.seasons && real && <ChapterMap t={t as ServerTitleDetail} />}
        <Extras t={t} onOpen={setTheater} />
        {real && surfaces > 0 && (
          <Suspense fallback={null}>
            <TitleSurfaces itemId={t.id} />
          </Suspense>
        )}
        {serverInfo && <Credits people={serverInfo.people} />}
        <TechSheet t={t} />
        {real && !linked && !t.seasons && <SubtitleFinder t={t as ServerTitleDetail} />}
        {real && !linked && t.seasons && <EpisodeSubtitleFinder t={t as ServerTitleDetail} />}
        {real && !linked && admin && (
          <Suspense fallback={null}>
            <SubtitleTranslation t={t as ServerTitleDetail} />
          </Suspense>
        )}
        <div className={styles.aboutRow}>
          <About t={t} />
          {t.credits.length > 0 && <Cast t={t} />}
          {serverInfo?.collection && <SagaCard saga={serverInfo.collection} />}
        </div>
        {!real && <Gallery t={t} />}
        {real && <SameGenre t={t} />}
        {similar.length > 0 && (
          <Shelf title={i18n.title.similar} columns={7} minItemWidth={140}>
            {similar.map((item) => (
              // i18n-ignore: CSS
              <PosterCard key={item.id} item={item} sizes="(min-width: 1400px) 220px, 16vw" />
            ))}
          </Shelf>
        )}
      </div>
      {theater !== null && <TrailerTheater t={t} start={theater} onClose={() => setTheater(null)} />}
    </div>
  )
}
