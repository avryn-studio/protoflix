import { codecName } from './codecs'
import type { PlaybackMode, PlaybackSession } from '../data/types'
import { api } from './api'
import { planReason } from '../api/errors'
import { optional } from '../api/resources/admin'
import { removeById, resource, upsertById, useResource } from '../api/store'
import { formatNumber, languageName, t } from '../i18n'

/*
 * The sessions playing on the server, for the admin (GET /api/v1/admin/sessions,
 * schema AdminPlaybackSession). Only what the server measures: no outgoing
 * bitrate (not measured), no media URL, no path.
 */

type SourceTrack = {
  codec?: string
  profile?: string
  width?: number
  height?: number
  bit_depth?: number
  hdr?: string
  channels?: number
  channel_layout?: string
  language?: string
}

type PlanTrack = {
  kind: 'video' | 'audio' | 'subtitle'
  action: 'copy' | 'transcode' | 'extract' | 'convert' | 'burn_in' | 'none'
  codec?: string
  out_codec?: string
  out_channels?: number
  out_width?: number
  out_height?: number
  out_bitrate?: number
  deinterlace?: boolean
  /** HDR brought to SDR on the way. */
  tone_map?: boolean
  /** Decoded by the hardware. */
  hw_decode?: boolean
  /** The encoder used: libx264 (processor) or a hardware one (h264_v4l2m2m…). */
  encoder?: string
}

export type ApiAdminSession = {
  id: string
  state: 'created' | 'negotiating' | 'ready' | 'playing' | 'paused' | 'seeking' | 'stalled' | 'completed' | 'stopped' | 'failed' | 'expired'
  mode: PlaybackMode
  duration_ms?: number
  position_ms?: number
  reasons: { code: string; track: string; message?: string; params?: Record<string, unknown> }[]
  account?: { id: string; display_name: string }
  device?: string
  client?: string
  item_id?: string
  title?: string
  /** A YouTube song played in passing (no item, no session): its artist and picture. */
  artist?: string
  image?: string
  episode?: { season: number; number: number; title?: string; untitled?: boolean } | null
  /** A work of someone's own library: `title` is the server's « Contenu privé ». */
  private?: boolean
  network?: 'local' | 'remote'
  source?: { video?: SourceTrack; audio?: SourceTrack }
  tracks?: PlanTrack[]
  encoder?: string | null
  transcode_speed?: number | null
  /** Several cards at once (ADR 0061): where the conversion runs now. Absent with a single chain. */
  chain?: { chain: string; label?: string; hybrid?: boolean } | null
  started_at?: string
  last_activity_at?: string
}

/** The admin view of a session, in the shape the session cards draw. */
export type AdminSessionView = PlaybackSession & {
  itemId?: string
  /** A picture given by the server itself (a song in passing has no item). */
  image?: string
  /** When the session began (ISO), for « depuis 12 min ». */
  startedAt?: string
  /** Server state, said for a person. */
  stateLabel: string
  /** Conversion slower than real time: the viewer will wait. */
  slow: boolean
}


const codec = (c?: string) => codecName(c, null, t.server.sessions.tracks.movText)

const layout = (tr?: SourceTrack | PlanTrack) => {
  const tt = t.server.sessions.tracks
  const ch = tr && 'channel_layout' in tr && tr.channel_layout ? tr.channel_layout : undefined
  const n = tr && 'channels' in tr ? tr.channels : tr && 'out_channels' in tr ? tr.out_channels : undefined
  if (ch) return ch.replace('(side)', '').replace('stereo', tt.stereo).replace('mono', tt.mono)
  if (n === 2) return tt.stereo
  if (n === 6) return '5.1'
  if (n === 8) return '7.1'
  return n ? tt.channels(n) : ''
}

const lang = (l?: string) => (l ? languageName(l) : '')

const join = (...parts: (string | false | undefined | null)[]) => parts.filter(Boolean).join(' · ')

function videoSource(v?: SourceTrack) {
  if (!v) return t.server.sessions.tracks.unknown
  return join(codec(v.codec) + (v.profile ? ` ${v.profile}` : ''), v.height ? `${v.height}p` : '', v.bit_depth ? t.server.sessions.tracks.bits(v.bit_depth) : '', v.hdr && v.hdr !== 'none' && v.hdr.toUpperCase())
}

function audioSource(a?: SourceTrack) {
  if (!a) return t.server.sessions.tracks.unknown
  return join(codec(a.codec), layout(a), lang(a.language))
}

/** What leaves the server for a track: "Original" when the file is read as it is. */
function output(tr: PlanTrack | undefined, mode: PlaybackMode) {
  const tt = t.server.sessions.tracks
  if (!tr) return mode === 'direct_play' ? tt.original : tt.copy
  switch (tr.action) {
    case 'copy':
      return mode === 'direct_play' ? tt.original : `${tt.copy} ${codec(tr.codec)}`.trim()
    case 'transcode': {
      const res = tr.out_height ? `${tr.out_height}p` : ''
      const rate = tr.out_bitrate ? tt.target(`${formatNumber(tr.out_bitrate / 1_000_000, 1)} ${t.units.bitrate.mbps}`) : ''
      // Video: which hands did the work (hardware or processor), and whether HDR became SDR.
      const hw = tr.kind === 'video' && tr.encoder && tr.encoder !== 'libx264' ? tt.byHardware : tr.kind === 'video' && tr.encoder ? tt.byProcessor : ''
      return join(codec(tr.out_codec) || tt.converted, res, tr.kind === 'audio' ? layout(tr) : '', rate, tr.deinterlace && tt.deinterlaced, tr.tone_map && 'HDR → SDR', hw) // i18n-ignore: technical names
    }
    case 'extract':
    case 'convert':
      return tt.apart(codec(tr.out_codec) || 'WebVTT')
    case 'burn_in':
      return tt.burnedIn
    default:
      return tt.notSent
  }
}

export function toSessionView(s: ApiAdminSession): AdminSessionView {
  const ts = t.server.sessions
  const tracks = s.tracks ?? []
  const v = tracks.find((x) => x.kind === 'video')
  const a = tracks.find((x) => x.kind === 'audio')
  const sub = tracks.find((x) => x.kind === 'subtitle' && x.action !== 'none')
  const ep = s.episode
  const state: PlaybackSession['state'] = s.state === 'paused' ? 'paused' : 'playing'
  return {
    id: s.id,
    itemId: s.item_id || undefined,
    image: s.image,
    startedAt: s.started_at,
    user: s.account?.display_name || ts.account,
    device: s.device || ts.unknownDevice,
    client: s.client || '',
    title: s.private ? ts.privateContent : s.title || ts.unknownTitle,
    subtitle: ep ? `${ts.episode(ep.season, ep.number)}${ep.title && !ep.untitled ? ` · ${ep.title}` : ''}` : s.artist || undefined,
    state,
    stateLabel: ts.states[s.state] ?? s.state,
    mode: s.mode,
    reasons: s.reasons.length ? s.reasons.map((r) => planReason(r, 'device')) : [ts.fileFits],
    position: (s.position_ms ?? 0) / 1000,
    duration: Math.max(1, (s.duration_ms ?? 0) / 1000),
    video: { source: videoSource(s.source?.video), output: output(v, s.mode) },
    audio: { source: audioSource(s.source?.audio), output: output(a, s.mode) },
    subtitles: sub ? { source: codec(sub.codec) || ts.tracks.textTrack, output: output(sub, s.mode) } : undefined,
    bitrateKbps: 0,
    encoder: s.encoder ?? undefined,
    card: s.chain ? (s.chain.hybrid ? ts.hybridOn(s.chain.label || s.chain.chain) : s.chain.label || s.chain.chain) : undefined,
    transcodeSpeed: s.transcode_speed ?? undefined,
    slow: s.transcode_speed != null && s.transcode_speed < 1,
    network: s.network ?? 'local',
  }
}

/** Sessions playing now; 'missing' when the server does not publish them. */
/** Sessions playing now, read every 5 s while shown (the server publishes no event for them yet). */
export const adminSessionsResource = resource<[], ApiAdminSession[]>({
  name: 'admin-sessions',
  fetch: (_, signal) => api<ApiAdminSession[]>('/api/v1/admin/sessions', { signal }),
  fresh: 5_000,
  // The server pushes each session (start, state, position every ~10 s) and its end; the 5 s read
  // only runs while the stream is down.
  events: {
    'sessions.updated': upsertById<ApiAdminSession>(),
    'sessions.ended': removeById<ApiAdminSession>(),
  },
  poll: 5_000,
})

/** Sessions playing now; 'missing' when the server does not publish them. */
export function useAdminSessions(): { status: 'loading' | 'missing' | 'failed' | 'ok'; items: AdminSessionView[] } {
  const snap = useResource(adminSessionsResource)
  const o = optional(snap)
  const items = snap.data ? snap.data.map(toSessionView) : []
  return { status: o.state, items }
}

type ItemArt = { artwork?: { kind: string; url: string; focus_x?: number }[] }

/** A wide image of a title (still, backdrop, thumb), from its catalogue entry. */
const itemImageResource = resource<[string], string | null>({
  name: 'item-image',
  fetch: ([id], signal) =>
    !id
      ? Promise.resolve(null)
      : api<ItemArt>(`/api/v1/items/${encodeURIComponent(id)}`, { signal }).then((it) => {
      const art = it.artwork ?? []
      return (art.find((x) => x.kind === 'still') ?? art.find((x) => x.kind === 'backdrop') ?? art.find((x) => x.kind === 'thumb'))?.url ?? null
    }),
  fresh: 10 * 60_000,
})

export function useItemImage(itemId?: string) {
  const snap = useResource(itemImageResource, itemId ?? '')
  return itemId ? (snap.data ?? null) : null
}
