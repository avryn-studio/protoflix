import { useEffect, useMemo, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { getTitle } from '../../data/titles'
import { episodeDetail, isServerId, toTitleDetail, useServerTitle } from '../../lib/library'
import type { ServerTitleDetail } from '../../lib/library'
import { resolve } from './playback'
import type { Playing } from './playback'
import { Player } from './PlayerView'
import { leftPlayerPage, opening } from './chain'
import { carryLimit, dropPrepared, pendingEpisode, prepareEpisode, readyEpisode, warmEpisode } from './nextUp'
import { useServerPlayback } from './serverPlayback'
import { usePlaybackPreferences } from '../../lib/playbackPrefs'
import type { PlaybackPreferences } from '../../lib/playbackPrefs'
import styles from './Player.module.css'
import { OPEN } from '../../lib/demo'
import { CLIPS, openVersion } from '../../lib/openDemo'
import { PageLoading } from '../../design/primitives/PageLoading'
import { NotFoundPage } from '../misc/NotFoundPage'
import { t as dict } from '../../i18n'
import { playerClosed, playerOpened } from '../together/together'

/*
 * /lecture/:id — which title and which episode, and what plays it: the
 * demo's clock, or a real file through a server session (useServerPlayback).
 * The view itself is PlayerView.
 */

export function PlayerPage() {
  const { id = '' } = useParams()
  const [params] = useSearchParams()
  // This page stays from one episode to the next; leaving it ends the full screen the player
  // asked for (on the whole page, so that it outlives each episode's view), and closes a next
  // episode prepared for nothing.
  useEffect(() => {
    playerOpened() // a room this tab is in lasts as long as the player page (ADR 0064)
    return () => {
      playerClosed()
      leftPlayerPage()
      dropPrepared()
      carryLimit(null) // the next sitting measures the link again
      if (document.fullscreenElement) void document.exitFullscreen()
    }
  }, [])
  if (isServerId(id)) return <ServerPlayerPage id={id} params={params} />
  return <DemoPlayerPage id={id} params={params} />
}

function DemoPlayerPage({ id, params }: { id: string; params: URLSearchParams }) {
  const t = getTitle(id)
  if (!t) {
    return (
      <div className={styles.missing}>
        <p>{dict.player.missing}</p>
        <Link to="/" viewTransition>
          {dict.player.backHome}
        </Link>
      </div>
    )
  }
  const s = Number(params.get('s')) || undefined
  const e = Number(params.get('e')) || undefined
  // One player per episode: position, overlays and timers start fresh.
  // ?t= starts at a given second (chapters on the title page).
  const at = Number(params.get('t'))
  const now = resolve(t, s, e)
  // ?dispo= : still downloading, only this share of the file is on the server (read in order).
  const dispo = Number(params.get('dispo'))
  const available = dispo > 0 && dispo < 1 ? dispo : undefined
  // The public demo: a real excerpt, through the real engine (lib/openDemo.ts answers for the server).
  if (OPEN && CLIPS[id]) return <OpenDemoPlayer key={`${id}-${s}-${e}`} t={t} now={{ ...now, start: at > 0 ? at : 0 }} id={id} />
  return (
    <Player
      key={`${id}-${s}-${e}`}
      t={t}
      available={available}
      now={at > 0 ? { ...now, start: Math.min(at, now.duration - 1) } : available ? { ...now, start: 0 } : now}
    />
  )
}

/* ---------- The public demo's excerpts ---------- */

/** The account's languages are the browser's in the demo: French first, as the demo speaks. */
const demoPrefs: PlaybackPreferences = { audio_languages: [], subtitle_languages: ['fr'], subtitle_mode: 'always' }

function OpenDemoPlayer({ t, now, id }: { t: ReturnType<typeof getTitle> & object; now: Playing; id: string }) {
  const version = openVersion(id)
  const [open] = useState(() => opening(version, demoPrefs))
  const engine = useServerPlayback({ itemId: id, versionId: version?.id, start: now.start, audio: open.audio, quality: open.quality, subtitle: open.text, burn: open.burn })
  const duration = engine.session?.duration_ms ? engine.session.duration_ms / 1000 : CLIPS[id].ms / 1000
  return <Player t={t} now={{ ...now, duration, start: Math.min(now.start, duration - 1) }} engine={{ ...engine, version, start: open.first, offerSub: open.offer, itemId: id }} />
}

/* ---------- A real file, through a server session ---------- */

function ServerPlayerPage({ id, params }: { id: string; params: URLSearchParams }) {
  const title = useServerTitle(id)
  const s = Number(params.get('s')) || undefined
  const e = Number(params.get('e')) || undefined
  // ?t= starts at that second; ?t=0 from the start (« Reprendre depuis le début »).
  const t0 = params.get('t')
  const at = t0 !== null && Number.isFinite(Number(t0)) ? Math.max(0, Number(t0)) : undefined
  if (title.state === 'loading') return <PageLoading shape="spinner" retitle />
  // Said as everywhere else a thing is missing, with its own title in the tab.
  if (title.state === 'missing') return <NotFoundPage title={dict.title.missing.title} text={title.reason} />
  const t = title.title
  const now = resolve(t, s, e)
  const epId = now.episode ? t.server.episodes[`${now.episode.season}-${now.episode.ep.n}`] : undefined
  return <ServerEpisode key={`${id}-${s}-${e}`} t={t} now={now} itemId={epId ?? t.id} at={at} />
}

/** For an episode, its own versions and tracks; for a film, the title's. */
function ServerEpisode({ t, now, itemId, at }: { t: ServerTitleDetail; now: Playing; itemId: string; at?: number }) {
  // Read ahead when this episode follows another (nextUp.ts): drawn at once.
  const [ep, setEp] = useState<ServerTitleDetail | null>(() => (itemId === t.id ? t : readyEpisode(itemId)))
  useEffect(() => {
    if (itemId === t.id || readyEpisode(itemId)) return
    const run = { live: true }
    const read = () => episodeDetail(itemId).then((d) => toTitleDetail(d))
    // Being read ahead: that reading, or a new one if it failed.
    const ahead = pendingEpisode(itemId)
    ;(ahead ? ahead.then((d) => d ?? read()) : read())
      .then((d) => run.live && setEp(d))
      .catch(() => run.live && setEp(t))
    return () => {
      run.live = false
    }
  }, [itemId, t])
  // The first tracks follow the account's languages: they are read before anything starts.
  const prefs = usePlaybackPreferences()
  if (!ep || !prefs) return <PageLoading shape="spinner" />
  // An episode keeps its own synopsis (the pause screen says what this one is about).
  const film: ServerTitleDetail = { ...t, synopsis: (ep !== t && ep.synopsis) || t.synopsis, file: ep.file, server: { ...t.server, versions: ep.server.versions, resumeMs: ep.server.resumeMs } }
  const start = at ?? film.server.resumeMs / 1000
  return <ServerPlayer t={film} now={{ ...now, start }} itemId={itemId} prefs={prefs} />
}

function ServerPlayer({ t, now, itemId, prefs }: { t: ServerTitleDetail; now: Playing; itemId: string; prefs: PlaybackPreferences }) {
  const version = t.server.versions[0]
  // Chosen once: the account's languages, those chosen in the player during this stay first (chain.ts).
  const [open] = useState(() => opening(version, prefs))
  const engine = useServerPlayback({
    itemId,
    versionId: version?.id,
    start: now.start,
    audio: open.audio,
    quality: open.quality,
    subtitle: open.text,
    burn: open.burn,
  })
  const duration = engine.session?.duration_ms ? engine.session.duration_ms / 1000 : now.duration
  // The next episode, prepared during the countdown so that it starts at once (nextUp.ts).
  const nextId = now.next ? t.server.episodes[`${now.next.season}-${now.next.ep.n}`] : undefined
  const next = useMemo(
    () => (nextId ? { warm: () => warmEpisode(nextId), prepare: (follows?: string) => prepareEpisode(nextId, prefs, follows), drop: () => dropPrepared(nextId) } : undefined),
    [nextId, prefs],
  )
  return <Player t={t} now={{ ...now, duration }} engine={{ ...engine, version, start: open.first, offerSub: open.offer, itemId, next }} />
}
