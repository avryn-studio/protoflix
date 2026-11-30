import { useEffect, useState } from 'react'
import { makeTv } from '../lib/tvGuide'
import type { Channel, Program, TvData } from '../data/tv'
import { api, ApiError } from './api'
import { resource } from '../api/store'

/*
 * Live TV from the server (ADR 0021): the Freebox's multiposte channels and
 * the XMLTV guide. When the server isn't reachable (front-end alone, demo
 * session), the TV page keeps its demo line-up.
 */

export type FreeboxState = 'absent' | 'detected' | 'pending' | 'linked' | 'denied'

export type FreeboxStatus = {
  state: FreeboxState
  host: string
  model?: string
  channels: number
  channels_all: number
  channels_tnt: number
  scope: 'all' | 'tnt'
  epg: boolean
  pvr: boolean
  xmltv_url: string
  max_streams: number
  active_streams: number
  last_sync_at?: string
  last_guide_at?: string
  last_error?: string
  pairing_expires_at?: string
}

export type FreeboxUpdate = Partial<Pick<FreeboxStatus, 'scope' | 'epg' | 'pvr' | 'xmltv_url' | 'max_streams'>>

type ProgrammeView = {
  id: string
  channel_id: string
  start: string
  end: string
  title: string
  subtitle?: string
  category?: string
  icon?: string
  /** The guide's picture relayed by the server (/api/v1/tv/programmes/{id}/image), when it offers one. */
  image?: string
}

/** A programme picture the browser may load: relayed by the server, or already https. Never a plain-http third party. */
export function programImage(p: Pick<ProgrammeView, 'icon' | 'image'>) {
  return [p.image, p.icon].find((u) => u?.startsWith('/api/') || u?.startsWith('https://'))
}

type ChannelView = {
  id: string
  number: number
  name: string
  quality: string
  source: string
  category?: 'tnt' | 'entertainment' | 'sport' | 'kids' | 'discovery' | 'news' | 'music' | 'regional' | 'international' | 'iptv'
  group?: string
  source_name?: string
  logo?: string
  now?: ProgrammeView
  next?: ProgrammeView
}

export type WatchInfo = {
  channel_id: string
  playlist: string
  quality: string
}

export type Playlist = {
  id: string
  name: string
  url: string
  enabled: boolean
  allow_local: boolean
  xmltv_url: string
  max_streams: number
  channels: number
  last_sync_at?: string
  last_error?: string
}

export type PlaylistInput = Partial<Pick<Playlist, 'name' | 'url' | 'enabled' | 'allow_local' | 'xmltv_url' | 'max_streams'>>

const pl = (id: string) => `/api/v1/tv/playlists/${encodeURIComponent(id)}`

export const playlistsApi = {
  list: () => api<Playlist[]>('/api/v1/tv/playlists'),
  add: (body: PlaylistInput) => api<Playlist>('/api/v1/tv/playlists', { method: 'POST', body }),
  update: (id: string, body: PlaylistInput) => api<Playlist>(pl(id), { method: 'PATCH', body }),
  remove: (id: string) => api<void>(pl(id), { method: 'DELETE' }),
  refresh: (id: string) => api<Playlist>(`${pl(id)}/refresh`, { method: 'POST' }),
}

export const freeboxApi = {
  status: () => api<FreeboxStatus>('/api/v1/tv/freebox'),
  update: (patch: FreeboxUpdate) => api<FreeboxStatus>('/api/v1/tv/freebox', { method: 'PATCH', body: patch }),
  pair: () => api<FreeboxStatus>('/api/v1/tv/freebox/pairing', { method: 'POST' }),
  cancelPairing: () => api<FreeboxStatus>('/api/v1/tv/freebox/pairing', { method: 'DELETE' }),
  unpair: () => api<void>('/api/v1/tv/freebox', { method: 'DELETE' }),
  refresh: (what: { channels?: boolean; guide?: boolean }) =>
    api<FreeboxStatus>('/api/v1/tv/freebox/refresh', {
      method: 'POST',
      body: what,
    }),
}

export const watchChannel = (id: string) =>
  api<WatchInfo>(`/api/v1/tv/channels/${encodeURIComponent(id)}/watch`, {
    method: 'POST',
  })

/** Server categories (Free's numbering) onto the page's. */
const categoryFrom: Record<NonNullable<ChannelView['category']>, Channel['category']> = {
  tnt: 'tnt',
  entertainment: 'general',
  sport: 'sport',
  kids: 'kids',
  discovery: 'docs',
  news: 'news',
  music: 'music',
  regional: 'regional',
  international: 'international',
  iptv: 'iptv',
}

/** Channel colours: the server knows no branding, so each gets a stable hue from its number. */
const palette = ['#5b84ff', '#d9a441', '#a07cf0', '#ef7b5b', '#34c27a', '#3fb6b0', '#ffb347', '#ff5fae']

function short(name: string) {
  const words = name
    .replace(/[^\p{L}\p{N} ]/gu, ' ')
    .split(/\s+/)
    .filter(Boolean)
  if (words.length === 1) return words[0].slice(0, 2)
  return (words[0][0] + (words[1].match(/^\d+$/) ? words[1] : words[1][0])).slice(0, 3)
}

function toProgram(p: ProgrammeView): Program {
  return {
    id: p.id,
    channel: p.channel_id,
    title: p.title,
    subtitle: p.subtitle || p.category,
    start: Date.parse(p.start),
    end: Date.parse(p.end),
    image: programImage(p),
  }
}

/** Loads the server's channels and guide; null while loading or when the server has none. */
/** The server's line-up and guide: undefined while the first answer is awaited, null when it has no channel. */
export function useLiveTv(): TvData | null | undefined {
  const [data, setData] = useState<TvData | null | undefined>(undefined)

  useEffect(() => {
    const ctl = new AbortController()
    const timer = { id: 0 }
    const load = async () => {
      try {
        const now = Date.now()
        const from = new Date(now - 3 * 3600_000).toISOString()
        const to = new Date(now + 9 * 3600_000).toISOString()
        const [chs, guide] = await Promise.all([
          api<ChannelView[]>('/api/v1/tv/channels', { signal: ctl.signal }),
          api<ProgrammeView[]>(`/api/v1/tv/guide?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`, { signal: ctl.signal }), // i18n-ignore: API path
        ])
        if (chs.length === 0) {
          setData(null)
        } else {
          const channels: Channel[] = chs.map((c) => ({
            id: c.id,
            number: c.number,
            name: c.name,
            short: short(c.name),
            color: palette[c.number % palette.length],
            category: categoryFrom[c.category ?? 'entertainment'],
            logo: c.logo,
          }))
          const seen = new Set<string>()
          const schedule: Program[] = []
          for (const p of [...guide, ...chs.flatMap((c) => [c.now, c.next])]) {
            if (p && !seen.has(p.id)) {
              seen.add(p.id)
              schedule.push(toProgram(p))
            }
          }
          setData(makeTv(channels, schedule, 'freebox'))
        }
      } catch (e) {
        if (ctl.signal.aborted) return
        setData(null)
        // No live TV API here (front-end alone): keep the demo, stop asking.
        if (e instanceof ApiError && e.status === 404) return
      }
      if (!ctl.signal.aborted) timer.id = window.setTimeout(load, 60_000)
    }
    load()
    return () => {
      ctl.abort()
      window.clearTimeout(timer.id)
    }
  }, [])

  return data
}

/** The line-up alone (no guide): the home's TV tile shows the first channels' logos. */
export const tvLineupResource = resource<[], Pick<ChannelView, 'id' | 'number' | 'name' | 'logo'>[]>({
  name: 'tv.lineup',
  fetch: (_, signal) => api('/api/v1/tv/channels', { signal }), // i18n-ignore: API path
  fresh: 300_000,
})
