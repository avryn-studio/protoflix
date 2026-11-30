/*
 * The next episode, prepared while the current one ends, so that it starts at once.
 *
 * When the countdown to the next episode begins, its details are read and its playback session
 * is opened on the server, exactly as its player would open it (same version, tracks, start and
 * capabilities): the server starts producing it during those seconds. The next player takes that
 * session instead of asking for one (useServerPlayback). Whatever is not taken is closed:
 *
 * - at once when the countdown is cancelled, or when the player's page is left;
 * - when the page itself goes away (pagehide, keepalive);
 * - after LEASE_MS otherwise (a seek back before the credits, a jump elsewhere), so that a
 *   conversion never runs on for nothing.
 *
 * One episode at a time. A session that never played saves nothing on the server: no resume
 * point, no history.
 */
import { api, csrfToken } from '../../lib/api'
import { episodeDetail, toTitleDetail } from '../../lib/library'
import type { ServerTitleDetail } from '../../lib/library'
import type { PlaybackPreferences } from '../../lib/playbackPrefs'
import { autoCapabilities, capabilitiesFor } from './capabilities'
import { dropPrefetched, handOverPrefetched, prefetchStream } from './prefetch'
import { profile } from './serverPlayback'
import type { ApiSession, ServerQuality } from './serverPlayback'
import { opening } from './chain'

/** How long a prepared session waits for its player before it is closed. */
export const LEASE_MS = 30_000

/** What the next player asks for: a prepared session is handed over only if it is exactly that. */
export type Wish = { itemId: string; versionId?: string; audio?: string; start: number; quality: ServerQuality; burn?: string }

type Slot = {
  itemId: string
  detail: Promise<ServerTitleDetail | null>
  /** Resolved once read, for a player drawn without waiting. */
  ready?: ServerTitleDetail
  session?: Promise<{ session: ApiSession; wish: Wish } | null>
  taken: boolean
  dropped: boolean
  lease: number
}

let slot: Slot | null = null

// The automatic quality's limit learned during this sitting (ADR 0026): the next episode starts
// under it instead of measuring the link again. Null: none yet; let go with the player's page.
let carried: number | null = null
export const carriedLimit = () => carried
export function carryLimit(limit: number | null) {
  carried = limit
}

const close = (id: string, keepalive = false) => {
  if (keepalive) {
    void fetch(`/api/v1/playback/sessions/${id}`, {
      method: 'DELETE',
      keepalive: true,
      credentials: 'include',
      headers: { 'X-CSRF-Token': csrfToken() },
    }).catch(() => {})
    return
  }
  void api(`/api/v1/playback/sessions/${id}`, { method: 'DELETE' }).catch(() => {})
}

function onPageHide() {
  dropPrepared(undefined, true)
}

/** The slot for this episode: the one there, or a new one (the previous one closed). */
function slotFor(itemId: string): Slot {
  if (slot && slot.itemId === itemId && !slot.dropped) return slot
  dropPrepared()
  const s: Slot = { itemId, detail: Promise.resolve(null), taken: false, dropped: false, lease: 0 }
  s.detail = episodeDetail(itemId)
    .then((d) => (s.ready = toTitleDetail(d)))
    .catch(() => null)
  slot = s
  return s
}

/** Reads the episode's details ahead (a pointer on « Épisode suivant »): cheap, nothing starts. */
export function warmEpisode(itemId: string) {
  slotFor(itemId)
}

/** The episode's details if they were read ahead; null otherwise (its player reads them). */
export function readyEpisode(itemId: string): ServerTitleDetail | null {
  return slot && slot.itemId === itemId && !slot.dropped ? (slot.ready ?? null) : null
}

/** The details being read ahead for this episode, if any. */
export function pendingEpisode(itemId: string): Promise<ServerTitleDetail | null> | null {
  return slot && slot.itemId === itemId && !slot.dropped ? slot.detail : null
}

/**
 * Opens the next episode's session now, as its player would; again for the same one: kept, lease
 * renewed. follows: the session this device still plays, which the server then keeps beside the
 * new one (its limit of two conversions per account would otherwise stop it during the credits).
 */
export function prepareEpisode(itemId: string, prefs: PlaybackPreferences, follows?: string) {
  const s = slotFor(itemId)
  window.clearTimeout(s.lease)
  s.lease = window.setTimeout(() => dropPrepared(itemId), LEASE_MS)
  if (s.session) return
  window.addEventListener('pagehide', onPageHide)
  s.session = s.detail
    .then(async (ep) => {
      if (!ep || s.dropped) return null
      // Opened as its player will open it (chain.ts): same tracks, quality and burnt subtitles.
      const version = ep.server.versions[0]
      const o = opening(version, prefs)
      const wish: Wish = { itemId, versionId: version?.id, audio: o.audio, start: ep.server.resumeMs / 1000, quality: o.quality, burn: o.burn }
      const session = await api<ApiSession>('/api/v1/playback/sessions', {
        method: 'POST',
        body: {
          item_id: itemId,
          version_id: wish.versionId,
          start_position_ms: Math.round(wish.start * 1000),
          audio_track_id: wish.audio,
          quality: wish.quality,
          subtitle_track_id: wish.burn,
          capabilities: await (wish.quality === 'auto' ? autoCapabilities(carried, profile()) : capabilitiesFor(wish.quality, profile())),
          follows,
        },
      })
      // Dropped while the server answered: closed at once.
      if (s.dropped) {
        close(session.id)
        return null
      }
      // Its first seconds come into memory now, so its picture shows at once (prefetch.ts).
      if (session.delivery.protocol === 'hls_fmp4') void prefetchStream(session.delivery.url, session.id)
      return { session, wish }
    })
    // Refused (no room for a conversion…): the next player asks for itself, as without this.
    .catch(() => null)
}

const same = (a: Wish, b: Wish) =>
  a.itemId === b.itemId &&
  a.versionId === b.versionId &&
  a.audio === b.audio &&
  a.quality === b.quality &&
  a.burn === b.burn &&
  Math.abs(a.start - b.start) < 1

/**
 * The prepared session for this wish, handed over once; null when there is none or it differs
 * (then closed). One being opened is waited for: asking the server again would open a second.
 */
export async function takePrepared(wish: Wish): Promise<ApiSession | null> {
  const s = slot
  // Another episode was chosen (the episode list): the one prepared is closed now.
  if (s && s.itemId !== wish.itemId) dropPrepared()
  if (!s || s.itemId !== wish.itemId || s.dropped || s.taken || !s.session) return null
  s.taken = true
  const got = await s.session
  window.clearTimeout(s.lease)
  window.removeEventListener('pagehide', onPageHide)
  if (slot === s) slot = null
  if (!got) return null
  if (!same(got.wish, wish)) {
    dropPrefetched()
    close(got.session.id)
    return null
  }
  handOverPrefetched()
  return got.session
}

/** Closes what was prepared and not taken (only for this episode when one is named). */
export function dropPrepared(itemId?: string, keepalive = false) {
  const s = slot
  if (!s || (itemId && s.itemId !== itemId)) return
  slot = null
  window.clearTimeout(s.lease)
  window.removeEventListener('pagehide', onPageHide)
  if (s.taken || s.dropped) return
  s.dropped = true
  dropPrefetched()
  void s.session?.then((got) => got && close(got.session.id, keepalive))
}
